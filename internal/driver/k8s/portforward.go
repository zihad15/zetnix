package k8s

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/zetnix/zetnix/internal/driver"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
)

// StartPortForward resolves a target Pod & container port (directly or via Service endpoints)
// and binds a Kubernetes SPDY port-forwarder on spec.ListenAddr:spec.ListenPort until ctx cancels.
func (d *Driver) StartPortForward(ctx context.Context, spec driver.PortForwardSpec) (string, func() error, error) {
	podName, podPort, err := d.resolveForwardTarget(ctx, spec)
	if err != nil {
		return "", nil, err
	}

	req := d.clientset.CoreV1().RESTClient().Post().
		Resource("pods").
		Namespace(spec.Namespace).
		Name(podName).
		SubResource("portforward")

	transport, upgrader, err := spdy.RoundTripperFor(d.restConfig)
	if err != nil {
		return "", nil, fmt.Errorf("create SPDY transport: %w", err)
	}
	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, req.URL())

	stopCh := make(chan struct{})
	readyCh := make(chan struct{})
	var errBuf bytes.Buffer
	portMapping := fmt.Sprintf("%d:%d", spec.ListenPort, podPort)

	pf, err := portforward.NewOnAddresses(
		dialer,
		[]string{spec.ListenAddr},
		[]string{portMapping},
		stopCh,
		readyCh,
		io.Discard,
		&errBuf,
	)
	if err != nil {
		return "", nil, fmt.Errorf("init portforwarder: %w", err)
	}

	runErrCh := make(chan error, 1)
	go func() {
		runErrCh <- pf.ForwardPorts()
	}()

	select {
	case <-readyCh:
		stopCleanup := context.AfterFunc(ctx, func() {
			close(stopCh)
		})
		waitFn := func() error {
			defer stopCleanup()
			runErr := <-runErrCh
			if ctx.Err() != nil {
				return nil
			}
			msg := strings.TrimSpace(errBuf.String())
			if runErr != nil && msg != "" {
				return fmt.Errorf("%v: %s", runErr, msg)
			}
			if msg != "" && runErr == nil {
				return fmt.Errorf("%s", msg)
			}
			return runErr
		}
		return podName, waitFn, nil

	case runErr := <-runErrCh:
		msg := strings.TrimSpace(errBuf.String())
		if msg != "" {
			return "", nil, fmt.Errorf("%v (%s)", runErr, msg)
		}
		return "", nil, runErr

	case <-ctx.Done():
		close(stopCh)
		<-runErrCh
		return "", nil, ctx.Err()

	case <-time.After(10 * time.Second):
		close(stopCh)
		return "", nil, fmt.Errorf("timed out binding %s:%d to %s/%s:%d", spec.ListenAddr, spec.ListenPort, spec.Namespace, podName, podPort)
	}
}

func (d *Driver) resolveForwardTarget(ctx context.Context, spec driver.PortForwardSpec) (string, int, error) {
	switch strings.ToLower(strings.TrimSpace(spec.TargetKind)) {
	case "pod":
		pod, err := d.clientset.CoreV1().Pods(spec.Namespace).Get(ctx, spec.TargetName, metav1.GetOptions{})
		if err != nil {
			return "", 0, err
		}
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			return "", 0, fmt.Errorf("pod %s/%s is in phase %s", spec.Namespace, spec.TargetName, pod.Status.Phase)
		}
		return pod.Name, spec.TargetPort, nil

	case "service":
		svc, err := d.clientset.CoreV1().Services(spec.Namespace).Get(ctx, spec.TargetName, metav1.GetOptions{})
		if err != nil {
			return "", 0, err
		}
		if len(svc.Spec.Selector) == 0 {
			return "", 0, fmt.Errorf("service %s/%s has no pod selector", spec.Namespace, spec.TargetName)
		}

		// Match requested Service port to its container TargetPort (numeric or named).
		var targetPortSpec intstr.IntOrString
		matchedPort := false
		for _, sp := range svc.Spec.Ports {
			if int(sp.Port) == spec.TargetPort {
				targetPortSpec = sp.TargetPort
				matchedPort = true
				break
			}
		}

		podName, err := d.pickServicePod(ctx, spec.Namespace, svc)
		if err != nil {
			return "", 0, err
		}

		resolvedPort := spec.TargetPort
		if matchedPort {
			if targetPortSpec.Type == intstr.Int && targetPortSpec.IntVal > 0 {
				resolvedPort = int(targetPortSpec.IntVal)
			} else if targetPortSpec.Type == intstr.String && targetPortSpec.StrVal != "" {
				if p, err := d.resolveNamedPodPort(ctx, spec.Namespace, podName, targetPortSpec.StrVal); err == nil && p > 0 {
					resolvedPort = p
				}
			}
		}
		return podName, resolvedPort, nil

	default:
		return "", 0, fmt.Errorf("unsupported forward target kind %q", spec.TargetKind)
	}
}

func (d *Driver) pickServicePod(ctx context.Context, ns string, svc *corev1.Service) (string, error) {
	if ep, err := d.clientset.CoreV1().Endpoints(ns).Get(ctx, svc.Name, metav1.GetOptions{}); err == nil {
		for _, sub := range ep.Subsets {
			for _, addr := range sub.Addresses {
				if addr.TargetRef != nil && addr.TargetRef.Kind == "Pod" && addr.TargetRef.Name != "" {
					return addr.TargetRef.Name, nil
				}
			}
		}
	}

	sel := labels.Set(svc.Spec.Selector).AsSelector().String()
	pods, err := d.clientset.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return "", err
	}
	for _, p := range pods.Items {
		if p.DeletionTimestamp == nil && p.Status.Phase == corev1.PodRunning {
			return p.Name, nil
		}
	}
	for _, p := range pods.Items {
		if p.DeletionTimestamp == nil && p.Status.Phase == corev1.PodPending {
			return p.Name, nil
		}
	}
	return "", fmt.Errorf("no active pods found backing Service %s/%s", ns, svc.Name)
}

func (d *Driver) resolveNamedPodPort(ctx context.Context, ns, podName, portName string) (int, error) {
	pod, err := d.clientset.CoreV1().Pods(ns).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return 0, err
	}
	for _, c := range pod.Spec.Containers {
		for _, cp := range c.Ports {
			if cp.Name == portName && cp.ContainerPort > 0 {
				return int(cp.ContainerPort), nil
			}
		}
	}
	return 0, fmt.Errorf("named port %q not found on pod %s/%s", portName, ns, podName)
}
