package portforward

import (
	"net"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/zetnix/zetnix/internal/driver"
	"github.com/zetnix/zetnix/internal/driver/demo"
)

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pickFreePort: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestManagerLifecycleAndPersistence(t *testing.T) {
	d := demo.New()
	drvMgr := driver.NewManager(d, "demo", "", nil)
	forwardsFile := filepath.Join(t.TempDir(), "forwards.json")

	mgr, err := NewManager(forwardsFile, ":1504", drvMgr)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	defer mgr.Close()

	// Reject reserved Zetnix console port
	if _, err := mgr.Create(CreateRequest{
		TargetKind: "Service",
		Namespace:  "production",
		TargetName: "checkout-api",
		TargetPort: 8080,
		ListenAddr: "127.0.0.1",
		ListenPort: 1504,
	}); err == nil {
		t.Fatalf("expected error binding reserved port 1504")
	}

	freePort := pickFreePort(t)
	rule, err := mgr.Create(CreateRequest{
		TargetKind: "Service",
		Namespace:  "production",
		TargetName: "checkout-api",
		TargetPort: 8080,
		ListenAddr: "127.0.0.1",
		ListenPort: freePort,
		CreatedBy:  "admin",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if !rule.Active || rule.ListenPort != freePort || rule.PodName == "" {
		t.Fatalf("unexpected created rule: %+v", rule)
	}

	// Verify the OS TCP socket is genuinely bound by confirming another listener cannot bind freePort
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort))
	if ln, err := net.Listen("tcp", addr); err == nil {
		_ = ln.Close()
		t.Fatalf("expected %s to be actively bound by portforward manager", addr)
	}

	// Duplicate listenPort must conflict cleanly
	if _, err := mgr.Create(CreateRequest{
		TargetKind: "Service",
		Namespace:  "production",
		TargetName: "edge-gateway",
		TargetPort: 80,
		ListenAddr: "0.0.0.0",
		ListenPort: freePort,
	}); err == nil {
		t.Fatalf("expected conflict on occupied listenPort")
	}

	// Close first manager and restore from disk into a fresh manager
	mgr.Close()
	mgr2, err := NewManager(forwardsFile, ":1504", drvMgr)
	if err != nil {
		t.Fatalf("restore NewManager failed: %v", err)
	}
	defer mgr2.Close()

	var restoredActive bool
	for i := 0; i < 25; i++ {
		rules := mgr2.List()
		if len(rules) == 1 && rules[0].Active {
			restoredActive = true
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !restoredActive {
		t.Fatalf("expected restored rule to become active, got: %+v", mgr2.List())
	}

	// Deleting stops listener and frees port immediately
	if err := mgr2.Delete(rule.ID); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if len(mgr2.List()) != 0 {
		t.Fatalf("expected empty list after delete")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("expected %s to be released immediately after Delete, got: %v", addr, err)
	}
	_ = ln.Close()
}
