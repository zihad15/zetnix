package demo

import (
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/zetnix/zetnix/internal/driver"
)

// StartPortForward binds a real TCP socket in Demo Mode so port-forward UI, port conflicts,
// persistence, and RBAC can be tested locally against simulated services and pods.
func (d *Driver) StartPortForward(ctx context.Context, spec driver.PortForwardSpec) (string, func() error, error) {
	podName, err := d.resolveDemoForwardPod(spec)
	if err != nil {
		return "", nil, err
	}

	addr := net.JoinHostPort(spec.ListenAddr, strconv.Itoa(spec.ListenPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", nil, err
	}

	var closeOnce sync.Once
	closeListener := func() {
		closeOnce.Do(func() {
			_ = ln.Close()
		})
	}
	stopCleanup := context.AfterFunc(ctx, closeListener)

	waitFn := func() error {
		defer stopCleanup()
		defer closeListener()
		for {
			conn, err := ln.Accept()
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = fmt.Fprintf(c, "Zetnix Demo TCP Forward active (%s/%s:%d -> pod/%s)\r\n",
					spec.Namespace, spec.TargetName, spec.TargetPort, podName)
				_, _ = io.Copy(io.Discard, c)
			}(conn)
		}
	}

	return podName, waitFn, nil
}

func (d *Driver) resolveDemoForwardPod(spec driver.PortForwardSpec) (string, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()

	switch strings.ToLower(strings.TrimSpace(spec.TargetKind)) {
	case "pod":
		for _, p := range d.pods {
			if p.Namespace == spec.Namespace && p.Name == spec.TargetName {
				return p.Name, nil
			}
		}
		return "", fmt.Errorf("pod %s/%s not found", spec.Namespace, spec.TargetName)

	case "service":
		var svcFound *driver.ServiceSummary
		for i := range d.services {
			if d.services[i].Namespace == spec.Namespace && d.services[i].Name == spec.TargetName {
				svcFound = &d.services[i]
				break
			}
		}
		if svcFound == nil {
			return "", fmt.Errorf("service %s/%s not found", spec.Namespace, spec.TargetName)
		}
		for _, p := range d.pods {
			if p.Namespace == spec.Namespace && labelsMatchDemo(svcFound.Selector, p.Labels) {
				return p.Name, nil
			}
		}
		return spec.TargetName + "-demo-pod", nil

	default:
		return "", fmt.Errorf("unsupported forward target kind %q", spec.TargetKind)
	}
}

func labelsMatchDemo(sel, lbls map[string]string) bool {
	if len(sel) == 0 {
		return false
	}
	for k, v := range sel {
		if lbls[k] != v {
			return false
		}
	}
	return true
}
