package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/zetnix/zetnix/internal/auth"
	"github.com/zetnix/zetnix/internal/driver"
	"github.com/zetnix/zetnix/internal/topology"
)

type clusterSnapshot struct {
	Cluster      driver.ClusterStatus      `json:"cluster"`
	Overview     *driver.ClusterOverview   `json:"overview"`
	Topology     *driver.TopologyGraph     `json:"topology"`
	Namespaces   []driver.NamespaceSummary `json:"namespaces"`
	Nodes        []driver.NodeSummary      `json:"nodes"`
	Pods         []driver.PodSummary       `json:"pods"`
	Workloads    []driver.WorkloadSummary  `json:"workloads"`
	Services     []driver.ServiceSummary   `json:"services"`
	Ingresses    []driver.IngressSummary   `json:"ingresses"`
	ConfigMaps   []driver.ConfigMapSummary `json:"configMaps"`
	Secrets      []driver.SecretSummary    `json:"secrets"`
	PVCs         []driver.PVCSummary       `json:"pvcs"`
	HPAs         []driver.HPASummary       `json:"hpas"`
	Events       []driver.EventSummary     `json:"events"`
	PortForwards []driver.PortForwardRule  `json:"portForwards"`
	Errors       []string                  `json:"errors,omitempty"`
}

// handleSnapshot fetches every resource kind once in parallel and derives Overview + Topology in memory.
// This cuts Kubernetes API traffic over SSH tunnels by ~3.5x and reduces 13 browser calls to 1.
func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	ctx := r.Context()
	fetchNS := scopeQueryNamespace(u, ns)
	drv := s.active()

	snap := clusterSnapshot{
		Namespaces: []driver.NamespaceSummary{},
		Nodes:      []driver.NodeSummary{},
		Pods:       []driver.PodSummary{},
		Workloads:  []driver.WorkloadSummary{},
		Services:   []driver.ServiceSummary{},
		Ingresses:  []driver.IngressSummary{},
		ConfigMaps: []driver.ConfigMapSummary{},
		Secrets:    []driver.SecretSummary{},
		PVCs:       []driver.PVCSummary{},
		HPAs:       []driver.HPASummary{},
		Events:     []driver.EventSummary{},
	}

	var mu sync.Mutex
	addErr := func(label string, err error) {
		if err == nil {
			return
		}
		mu.Lock()
		snap.Errors = append(snap.Errors, label+": "+err.Error())
		mu.Unlock()
	}

	var wg sync.WaitGroup
	wg.Add(12)

	go func() {
		defer wg.Done()
		st := s.manager.Status(ctx)
		if !u.IsAdmin() {
			st.Contexts = nil
			st.APIServerURL = ""
		}
		snap.Cluster = st
	}()
	go func() {
		defer wg.Done()
		v, err := drv.ListNamespaces(ctx)
		if err != nil {
			addErr("namespaces", err)
			return
		}
		if v != nil {
			snap.Namespaces = v
		}
	}()
	go func() {
		defer wg.Done()
		if !u.IsAdmin() {
			return
		}
		v, err := drv.ListNodes(ctx)
		if err != nil {
			addErr("nodes", err)
			return
		}
		if v != nil {
			snap.Nodes = v
		}
	}()
	go func() {
		defer wg.Done()
		v, err := drv.ListPods(ctx, fetchNS)
		if err != nil {
			addErr("pods", err)
			return
		}
		if v != nil {
			snap.Pods = v
		}
	}()
	go func() {
		defer wg.Done()
		v, err := drv.ListWorkloads(ctx, "all", fetchNS)
		if err != nil {
			addErr("workloads", err)
			return
		}
		if v != nil {
			snap.Workloads = v
		}
	}()
	go func() {
		defer wg.Done()
		v, err := drv.ListServices(ctx, fetchNS)
		if err != nil {
			addErr("services", err)
			return
		}
		if v != nil {
			snap.Services = v
		}
	}()
	go func() {
		defer wg.Done()
		v, err := drv.ListIngresses(ctx, fetchNS)
		if err != nil {
			addErr("ingresses", err)
			return
		}
		if v != nil {
			snap.Ingresses = v
		}
	}()
	go func() {
		defer wg.Done()
		v, err := drv.ListConfigMaps(ctx, fetchNS)
		if err != nil {
			addErr("configmaps", err)
			return
		}
		if v != nil {
			snap.ConfigMaps = v
		}
	}()
	go func() {
		defer wg.Done()
		v, err := drv.ListSecrets(ctx, fetchNS)
		if err != nil {
			addErr("secrets", err)
			return
		}
		if v != nil {
			snap.Secrets = v
		}
	}()
	go func() {
		defer wg.Done()
		v, err := drv.ListPVCs(ctx, fetchNS)
		if err != nil {
			addErr("pvcs", err)
			return
		}
		if v != nil {
			snap.PVCs = v
		}
	}()
	go func() {
		defer wg.Done()
		v, err := drv.ListHPAs(ctx, fetchNS)
		if err != nil {
			addErr("hpas", err)
			return
		}
		if v != nil {
			snap.HPAs = v
		}
	}()
	go func() {
		defer wg.Done()
		v, err := drv.ListEvents(ctx, fetchNS)
		if err != nil {
			addErr("events", err)
			return
		}
		if v != nil {
			snap.Events = v
		}
	}()

	wg.Wait()

	snap.Namespaces = filterByNamespace(snap.Namespaces, u, func(x driver.NamespaceSummary) string { return x.Name })
	snap.Pods = filterByNamespace(snap.Pods, u, func(x driver.PodSummary) string { return x.Namespace })
	snap.Workloads = filterByNamespace(snap.Workloads, u, func(x driver.WorkloadSummary) string { return x.Namespace })
	snap.Services = filterByNamespace(snap.Services, u, func(x driver.ServiceSummary) string { return x.Namespace })
	snap.Ingresses = filterByNamespace(snap.Ingresses, u, func(x driver.IngressSummary) string { return x.Namespace })
	snap.ConfigMaps = filterByNamespace(snap.ConfigMaps, u, func(x driver.ConfigMapSummary) string { return x.Namespace })
	snap.Secrets = filterByNamespace(snap.Secrets, u, func(x driver.SecretSummary) string { return x.Namespace })
	snap.PVCs = filterByNamespace(snap.PVCs, u, func(x driver.PVCSummary) string { return x.Namespace })
	snap.HPAs = filterByNamespace(snap.HPAs, u, func(x driver.HPASummary) string { return x.Namespace })
	snap.Events = filterByNamespace(snap.Events, u, func(x driver.EventSummary) string { return x.Namespace })
	if s.forwards != nil {
		snap.PortForwards = filterByNamespace(s.forwards.List(), u, func(x driver.PortForwardRule) string { return x.Namespace })
	} else {
		snap.PortForwards = []driver.PortForwardRule{}
	}

	snap.Overview = buildOverviewFromData(ns, snap.Namespaces, snap.Nodes, snap.Pods, snap.Workloads, snap.Services, snap.Ingresses, snap.PVCs, snap.HPAs, snap.Events, snap.Cluster.MetricsAvailable)
	snap.Topology = topology.BuildFromData(ns, snap.Workloads, snap.Pods, snap.Services, snap.Ingresses, snap.PVCs)

	writeJSON(w, http.StatusOK, snap)
}

func buildOverviewFromData(
	namespace string,
	namespaces []driver.NamespaceSummary,
	nodes []driver.NodeSummary,
	pods []driver.PodSummary,
	workloads []driver.WorkloadSummary,
	services []driver.ServiceSummary,
	ingresses []driver.IngressSummary,
	pvcs []driver.PVCSummary,
	hpas []driver.HPASummary,
	events []driver.EventSummary,
	clusterMetricsAvail bool,
) *driver.ClusterOverview {
	ov := &driver.ClusterOverview{
		Namespace:       namespace,
		NodesTotal:      len(nodes),
		NamespacesCount: len(namespaces),
		Services:        len(services),
		Ingresses:       len(ingresses),
		PVCs:            len(pvcs),
		HPAs:            len(hpas),
		RecentEvents:    []driver.EventSummary{},
		UpdatedAt:       time.Now().UTC(),
	}

	var totalCPU, usedCPU, totalMem, usedMem int64
	var podsCap int
	for _, n := range nodes {
		if n.Status == "Ready" {
			ov.NodesReady++
		}
		totalCPU += int64(n.CPUCapacityCores * 1000)
		usedCPU += n.CPUUsedMilli
		totalMem += n.MemCapacityMiB
		usedMem += n.MemUsedMiB
		podsCap += int(n.PodsCapacity)
	}

	metricsAvail := clusterMetricsAvail || usedCPU > 0 || usedMem > 0
	for _, p := range pods {
		ov.Pods.Total++
		if p.CPUUsageMilli > 0 || p.MemoryUsageMiB > 0 {
			metricsAvail = true
		}
		if len(nodes) == 0 {
			usedCPU += p.CPUUsageMilli
			usedMem += p.MemoryUsageMiB
		}
		if p.StatusReason == "Terminating" {
			ov.Pods.Terminating++
		} else if p.StatusReason == "CrashLoopBackOff" || p.StatusReason == "ImagePullBackOff" {
			ov.Pods.CrashLoop++
		} else {
			switch p.Phase {
			case "Running":
				ov.Pods.Running++
			case "Pending":
				ov.Pods.Pending++
			case "Succeeded":
				ov.Pods.Succeeded++
			case "Failed":
				ov.Pods.Failed++
			}
		}
	}

	for _, w := range workloads {
		switch w.Kind {
		case "Deployment":
			ov.DeploymentsTotal++
			if w.ReadyReplicas >= w.DesiredReplicas && w.DesiredReplicas > 0 {
				ov.DeploymentsReady++
			}
		case "StatefulSet":
			ov.StatefulSets++
		case "DaemonSet":
			ov.DaemonSets++
		case "Job", "CronJob":
			ov.Jobs++
		}
	}

	ov.MetricsAvailable = metricsAvail
	ov.Usage = driver.ResourceUsage{
		UsedMilliCPU:   usedCPU,
		TotalMilliCPU:  totalCPU,
		UsedMemoryMiB:  usedMem,
		TotalMemoryMiB: totalMem,
		PodsRunning:    ov.Pods.Running,
		PodsCapacity:   podsCap,
	}
	if totalCPU > 0 {
		ov.Usage.CPUPercent = float64(usedCPU) / float64(totalCPU) * 100.0
	}
	if totalMem > 0 {
		ov.Usage.MemoryPercent = float64(usedMem) / float64(totalMem) * 100.0
	}

	score := 100
	if ov.NodesTotal > 0 && ov.NodesReady < ov.NodesTotal {
		score -= (ov.NodesTotal - ov.NodesReady) * 18
	}
	score -= ov.Pods.CrashLoop * 12
	score -= ov.Pods.Failed * 8
	score -= ov.Pods.Pending * 3
	if score < 10 {
		score = 10
	}
	ov.HealthScore = score

	if len(events) > 12 {
		ov.RecentEvents = events[:12]
	} else if len(events) > 0 {
		ov.RecentEvents = events
	}
	return ov
}

func (s *Server) buildScopedOverview(ctx context.Context, u auth.User, ns string) (*driver.ClusterOverview, error) {
	drv := s.active()
	fetchNS := scopeQueryNamespace(u, ns)

	namespaces, err := drv.ListNamespaces(ctx)
	if err != nil {
		return nil, err
	}
	pods, err := drv.ListPods(ctx, fetchNS)
	if err != nil {
		return nil, err
	}
	workloads, err := drv.ListWorkloads(ctx, "all", fetchNS)
	if err != nil {
		return nil, err
	}
	services, err := drv.ListServices(ctx, fetchNS)
	if err != nil {
		return nil, err
	}
	ingresses, err := drv.ListIngresses(ctx, fetchNS)
	if err != nil {
		return nil, err
	}
	pvcs, err := drv.ListPVCs(ctx, fetchNS)
	if err != nil {
		return nil, err
	}
	hpas, err := drv.ListHPAs(ctx, fetchNS)
	if err != nil {
		hpas = []driver.HPASummary{}
	}
	events, err := drv.ListEvents(ctx, fetchNS)
	if err != nil {
		return nil, err
	}

	namespaces = filterByNamespace(namespaces, u, func(x driver.NamespaceSummary) string { return x.Name })
	pods = filterByNamespace(pods, u, func(x driver.PodSummary) string { return x.Namespace })
	workloads = filterByNamespace(workloads, u, func(x driver.WorkloadSummary) string { return x.Namespace })
	services = filterByNamespace(services, u, func(x driver.ServiceSummary) string { return x.Namespace })
	ingresses = filterByNamespace(ingresses, u, func(x driver.IngressSummary) string { return x.Namespace })
	pvcs = filterByNamespace(pvcs, u, func(x driver.PVCSummary) string { return x.Namespace })
	hpas = filterByNamespace(hpas, u, func(x driver.HPASummary) string { return x.Namespace })
	events = filterByNamespace(events, u, func(x driver.EventSummary) string { return x.Namespace })

	st := s.manager.Status(ctx)
	return buildOverviewFromData(ns, namespaces, nil, pods, workloads, services, ingresses, pvcs, hpas, events, st.MetricsAvailable), nil
}
