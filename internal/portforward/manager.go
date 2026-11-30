package portforward

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zetnix/zetnix/internal/driver"
)

// CreateRequest defines parameters for opening a host-to-Kubernetes TCP port forward.
type CreateRequest struct {
	TargetKind string `json:"targetKind"`
	Namespace  string `json:"namespace"`
	TargetName string `json:"targetName"`
	TargetPort int    `json:"targetPort"`
	ListenAddr string `json:"listenAddr"`
	ListenPort int    `json:"listenPort"`
	CreatedBy  string `json:"createdBy,omitempty"`
}

type managedEntry struct {
	rule   driver.PortForwardRule
	cancel context.CancelFunc
	done   chan struct{}
}

// Manager coordinates active TCP port-forward listeners, pod-restart supervision, and JSON persistence.
type Manager struct {
	mu           sync.RWMutex
	createMu     sync.Mutex
	filePath     string
	reservedPort int
	drvManager   *driver.Manager
	entries      map[string]*managedEntry
	ctx          context.Context
	cancel       context.CancelFunc
}

// NewManager initializes a PortForward Manager and restores persisted rules if filePath exists.
func NewManager(filePath, serverAddr string, drvManager *driver.Manager) (*Manager, error) {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		filePath:     strings.TrimSpace(filePath),
		reservedPort: parsePortFromAddr(serverAddr),
		drvManager:   drvManager,
		entries:      make(map[string]*managedEntry),
		ctx:          ctx,
		cancel:       cancel,
	}

	if err := m.restoreFromDisk(); err != nil {
		cancel()
		return nil, err
	}
	return m, nil
}

// Persistent reports whether port-forward rules are backed by a JSON file on disk.
func (m *Manager) Persistent() bool {
	return m.filePath != ""
}

// List returns all configured port-forward rules sorted by creation time (newest first).
func (m *Manager) List() []driver.PortForwardRule {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]driver.PortForwardRule, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, e.rule)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ListenPort != out[j].ListenPort {
			return out[i].ListenPort < out[j].ListenPort
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

// Get returns a single port-forward rule by ID.
func (m *Manager) Get(id string) (driver.PortForwardRule, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.entries[id]
	if !ok {
		return driver.PortForwardRule{}, false
	}
	return e.rule, true
}

// Create validates a new port-forward rule, binds the host TCP socket immediately, and starts supervision.
func (m *Manager) Create(req CreateRequest) (driver.PortForwardRule, error) {
	spec, err := m.normalizeAndValidate(req)
	if err != nil {
		return driver.PortForwardRule{}, err
	}

	m.createMu.Lock()
	defer m.createMu.Unlock()

	if err := m.checkConflict(spec.ListenAddr, spec.ListenPort); err != nil {
		return driver.PortForwardRule{}, err
	}

	drv := m.drvManager.Active()
	pfDrv, ok := drv.(driver.PortForwarderDriver)
	if !ok {
		return driver.PortForwardRule{}, fmt.Errorf("active cluster driver does not support port forwarding")
	}

	ruleCtx, cancel := context.WithCancel(m.ctx)
	podName, waitFn, err := pfDrv.StartPortForward(ruleCtx, spec)
	if err != nil {
		cancel()
		return driver.PortForwardRule{}, err
	}

	done := make(chan struct{})
	rule := driver.PortForwardRule{
		PortForwardSpec: spec,
		Active:          true,
		PodName:         podName,
	}

	m.mu.Lock()
	m.entries[spec.ID] = &managedEntry{
		rule:   rule,
		cancel: cancel,
		done:   done,
	}
	saveErr := m.saveLocked()
	m.mu.Unlock()

	if saveErr != nil {
		cancel()
		m.mu.Lock()
		delete(m.entries, spec.ID)
		m.mu.Unlock()
		_ = waitFn()
		close(done)
		return driver.PortForwardRule{}, saveErr
	}

	go m.supervise(spec.ID, spec, waitFn, ruleCtx, done)
	return rule, nil
}

// Delete stops an active port-forward listener cleanly, waits for socket closure, and updates disk state.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	entry, ok := m.entries[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("port forward %q not found", id)
	}
	delete(m.entries, id)
	if err := m.saveLocked(); err != nil {
		m.entries[id] = entry
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()

	entry.cancel()
	select {
	case <-entry.done:
	case <-time.After(2 * time.Second):
	}
	return nil
}

// RestartAll restarts active tunnels against the currently selected ClusterDriver.
func (m *Manager) RestartAll() {
	m.mu.RLock()
	specs := make([]driver.PortForwardSpec, 0, len(m.entries))
	oldEntries := make([]*managedEntry, 0, len(m.entries))
	for _, e := range m.entries {
		specs = append(specs, e.rule.PortForwardSpec)
		oldEntries = append(oldEntries, e)
	}
	m.mu.RUnlock()

	for _, e := range oldEntries {
		e.cancel()
	}
	for _, e := range oldEntries {
		select {
		case <-e.done:
		case <-time.After(2 * time.Second):
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	for _, spec := range specs {
		if _, exists := m.entries[spec.ID]; !exists {
			continue
		}
		m.spawnSupervisedLocked(spec)
	}
}

// Close shuts down every active TCP forward listener cleanly.
func (m *Manager) Close() {
	m.cancel()
	m.mu.RLock()
	dones := make([]chan struct{}, 0, len(m.entries))
	for _, e := range m.entries {
		dones = append(dones, e.done)
	}
	m.mu.RUnlock()

	deadline := time.After(3 * time.Second)
	for _, ch := range dones {
		select {
		case <-ch:
		case <-deadline:
			return
		}
	}
}

func (m *Manager) spawnSupervisedLocked(spec driver.PortForwardSpec) {
	ruleCtx, cancel := context.WithCancel(m.ctx)
	done := make(chan struct{})
	m.entries[spec.ID] = &managedEntry{
		rule: driver.PortForwardRule{
			PortForwardSpec: spec,
			Active:          false,
			LastError:       "initializing tunnel...",
		},
		cancel: cancel,
		done:   done,
	}
	go m.supervise(spec.ID, spec, nil, ruleCtx, done)
}

func (m *Manager) supervise(id string, spec driver.PortForwardSpec, initialWait func() error, ctx context.Context, done chan struct{}) {
	defer close(done)

	waitFn := initialWait
	for {
		if ctx.Err() != nil {
			return
		}

		if waitFn == nil {
			drv := m.drvManager.Active()
			pfDrv, ok := drv.(driver.PortForwarderDriver)
			if !ok {
				m.setStatus(id, false, "", "active cluster driver does not support port forwarding")
			} else {
				podName, nextWait, err := pfDrv.StartPortForward(ctx, spec)
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					m.setStatus(id, false, "", err.Error())
				} else {
					m.setStatus(id, true, podName, "")
					waitFn = nextWait
				}
			}
		}

		if waitFn != nil {
			err := waitFn()
			waitFn = nil
			if ctx.Err() != nil {
				return
			}
			msg := "connection to pod closed, reconnecting..."
			if err != nil {
				msg = err.Error()
			}
			m.setStatus(id, false, "", msg)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(2500 * time.Millisecond):
		}
	}
}

func (m *Manager) setStatus(id string, active bool, podName, lastErr string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[id]
	if !ok {
		return
	}
	e.rule.Active = active
	if podName != "" {
		e.rule.PodName = podName
	}
	e.rule.LastError = lastErr
}

func (m *Manager) normalizeAndValidate(req CreateRequest) (driver.PortForwardSpec, error) {
	kind := strings.ToLower(strings.TrimSpace(req.TargetKind))
	switch kind {
	case "service", "svc", "":
		req.TargetKind = "Service"
	case "pod", "po":
		req.TargetKind = "Pod"
	default:
		return driver.PortForwardSpec{}, fmt.Errorf("targetKind must be Service or Pod")
	}

	req.Namespace = strings.TrimSpace(req.Namespace)
	req.TargetName = strings.TrimSpace(req.TargetName)
	if req.Namespace == "" || req.TargetName == "" {
		return driver.PortForwardSpec{}, fmt.Errorf("namespace and targetName are required")
	}
	if req.TargetPort < 1 || req.TargetPort > 65535 {
		return driver.PortForwardSpec{}, fmt.Errorf("targetPort must be between 1 and 65535")
	}
	if req.ListenPort < 1 || req.ListenPort > 65535 {
		return driver.PortForwardSpec{}, fmt.Errorf("listenPort must be between 1 and 65535")
	}
	if m.reservedPort > 0 && req.ListenPort == m.reservedPort {
		return driver.PortForwardSpec{}, fmt.Errorf("port %d is reserved by Zetnix web console", m.reservedPort)
	}

	addr := strings.TrimSpace(req.ListenAddr)
	if addr == "" {
		addr = "0.0.0.0"
	}
	if addr != "0.0.0.0" && addr != "127.0.0.1" {
		return driver.PortForwardSpec{}, fmt.Errorf("listenAddr must be 0.0.0.0 (global VPS IP) or 127.0.0.1 (localhost)")
	}

	return driver.PortForwardSpec{
		ID:         newForwardID(),
		TargetKind: req.TargetKind,
		Namespace:  req.Namespace,
		TargetName: req.TargetName,
		TargetPort: req.TargetPort,
		ListenAddr: addr,
		ListenPort: req.ListenPort,
		CreatedBy:  strings.TrimSpace(req.CreatedBy),
		CreatedAt:  time.Now().UTC(),
	}, nil
}

func (m *Manager) checkConflict(addr string, port int) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, e := range m.entries {
		if e.rule.ListenPort != port {
			continue
		}
		if e.rule.ListenAddr == "0.0.0.0" || addr == "0.0.0.0" || e.rule.ListenAddr == addr {
			return fmt.Errorf("host port %d is already forwarded to %s/%s:%d",
				port, e.rule.Namespace, e.rule.TargetName, e.rule.TargetPort)
		}
	}
	return nil
}

func (m *Manager) restoreFromDisk() error {
	if m.filePath == "" {
		return nil
	}
	data, err := os.ReadFile(m.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read forwards file: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	var specs []driver.PortForwardSpec
	if err := json.Unmarshal(data, &specs); err != nil {
		return fmt.Errorf("parse forwards file: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, spec := range specs {
		if spec.ID == "" || spec.Namespace == "" || spec.TargetName == "" || spec.ListenPort <= 0 {
			continue
		}
		m.spawnSupervisedLocked(spec)
	}
	return nil
}

func (m *Manager) saveLocked() error {
	if m.filePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(m.filePath), 0o700); err != nil {
		return fmt.Errorf("create forwards dir: %w", err)
	}
	specs := make([]driver.PortForwardSpec, 0, len(m.entries))
	for _, e := range m.entries {
		specs = append(specs, e.rule.PortForwardSpec)
	}
	sort.Slice(specs, func(i, j int) bool {
		return specs[i].ListenPort < specs[j].ListenPort
	})
	raw, err := json.MarshalIndent(specs, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write forwards file: %w", err)
	}
	return os.Rename(tmp, m.filePath)
}

func parsePortFromAddr(addr string) int {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return 0
	}
	if _, portStr, err := net.SplitHostPort(addr); err == nil {
		if p, err := strconv.Atoi(portStr); err == nil {
			return p
		}
	}
	if strings.HasPrefix(addr, ":") {
		if p, err := strconv.Atoi(strings.TrimPrefix(addr, ":")); err == nil {
			return p
		}
	}
	return 0
}

func newForwardID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "pf-" + hex.EncodeToString(b)
}
