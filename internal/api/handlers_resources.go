package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/zetnix/zetnix/internal/driver"
	"github.com/zetnix/zetnix/internal/topology"
)

func queryNamespace(r *http.Request) string {
	ns := strings.TrimSpace(r.URL.Query().Get("namespace"))
	if ns == "" {
		return "all"
	}
	return ns
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	var (
		ov  *driver.ClusterOverview
		err error
	)
	if !u.IsAdmin() {
		ov, err = s.buildScopedOverview(r.Context(), u, ns)
	} else {
		ov, err = s.active().Overview(r.Context(), ns)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleTopology(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	if u.IsAdmin() {
		graph, err := topology.Build(r.Context(), s.active(), ns)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, graph)
		return
	}

	drv := s.active()
	fetchNS := scopeQueryNamespace(u, ns)
	workloads, err := drv.ListWorkloads(r.Context(), "all", fetchNS)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pods, err := drv.ListPods(r.Context(), fetchNS)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	services, err := drv.ListServices(r.Context(), fetchNS)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ingresses, err := drv.ListIngresses(r.Context(), fetchNS)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pvcs, err := drv.ListPVCs(r.Context(), fetchNS)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	graph := topology.BuildFromData(
		ns,
		filterByNamespace(workloads, u, func(x driver.WorkloadSummary) string { return x.Namespace }),
		filterByNamespace(pods, u, func(x driver.PodSummary) string { return x.Namespace }),
		filterByNamespace(services, u, func(x driver.ServiceSummary) string { return x.Namespace }),
		filterByNamespace(ingresses, u, func(x driver.IngressSummary) string { return x.Namespace }),
		filterByNamespace(pvcs, u, func(x driver.PVCSummary) string { return x.Namespace }),
	)
	writeJSON(w, http.StatusOK, graph)
}

func (s *Server) handleListNamespaces(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	items, err := s.active().ListNamespaces(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterByNamespace(items, u, func(x driver.NamespaceSummary) string { return x.Name }))
}

func (s *Server) handleCreateNamespace(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "namespace name is required")
		return
	}
	ns, err := s.active().CreateNamespace(r.Context(), strings.TrimSpace(body.Name))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, ns)
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	items, err := s.active().ListNodes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleListPods(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	items, err := s.active().ListPods(r.Context(), scopeQueryNamespace(u, ns))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterByNamespace(items, u, func(x driver.PodSummary) string { return x.Namespace }))
}

func (s *Server) handleListWorkloads(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "all"
	}
	items, err := s.active().ListWorkloads(r.Context(), kind, scopeQueryNamespace(u, ns))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterByNamespace(items, u, func(x driver.WorkloadSummary) string { return x.Namespace }))
}

func (s *Server) handleListServices(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	items, err := s.active().ListServices(r.Context(), scopeQueryNamespace(u, ns))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterByNamespace(items, u, func(x driver.ServiceSummary) string { return x.Namespace }))
}

func (s *Server) handleListIngresses(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	items, err := s.active().ListIngresses(r.Context(), scopeQueryNamespace(u, ns))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterByNamespace(items, u, func(x driver.IngressSummary) string { return x.Namespace }))
}

func (s *Server) handleListConfigMaps(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	items, err := s.active().ListConfigMaps(r.Context(), scopeQueryNamespace(u, ns))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterByNamespace(items, u, func(x driver.ConfigMapSummary) string { return x.Namespace }))
}

func (s *Server) handleListSecrets(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	items, err := s.active().ListSecrets(r.Context(), scopeQueryNamespace(u, ns))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterByNamespace(items, u, func(x driver.SecretSummary) string { return x.Namespace }))
}

func (s *Server) handleListPVCs(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	items, err := s.active().ListPVCs(r.Context(), scopeQueryNamespace(u, ns))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterByNamespace(items, u, func(x driver.PVCSummary) string { return x.Namespace }))
}

func (s *Server) handleListHPAs(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	items, err := s.active().ListHPAs(r.Context(), scopeQueryNamespace(u, ns))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterByNamespace(items, u, func(x driver.HPASummary) string { return x.Namespace }))
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	u, ns, ok := s.requireNamespaceRead(w, r, queryNamespace(r))
	if !ok {
		return
	}
	items, err := s.active().ListEvents(r.Context(), scopeQueryNamespace(u, ns))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, filterByNamespace(items, u, func(x driver.EventSummary) string { return x.Namespace }))
}

func (s *Server) handleGetYAML(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	ns := strings.TrimSpace(r.URL.Query().Get("namespace"))
	name := r.URL.Query().Get("name")
	if kind == "" || name == "" {
		writeError(w, http.StatusBadRequest, "kind and name query parameters are required")
		return
	}
	u := s.currentUser(r)
	if !u.IsAdmin() {
		if isClusterScopedKind(kind) || ns == "" {
			writeError(w, http.StatusForbidden, "cluster-scoped resource inspection requires admin role")
			return
		}
		if !u.CanAccessNamespace(ns) {
			writeError(w, http.StatusForbidden, "access denied for namespace "+ns)
			return
		}
	}
	y, err := s.active().GetYAML(r.Context(), kind, ns, name)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": y})
}

func (s *Server) handleApplyYAML(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireWrite(w, r)
	if !ok {
		return
	}
	var body struct {
		YAML string `json:"yaml"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.YAML) == "" {
		writeError(w, http.StatusBadRequest, "yaml body is required")
		return
	}
	if err := validateApplyYAMLAccess(u, body.YAML); err != nil {
		var checkErr yamlCheckError
		if errors.As(err, &checkErr) {
			writeError(w, checkErr.status, checkErr.msg)
			return
		}
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	res, err := s.active().ApplyYAML(r.Context(), body.YAML)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDeleteResource(w http.ResponseWriter, r *http.Request) {
	u, ok := s.requireWrite(w, r)
	if !ok {
		return
	}
	kind := r.URL.Query().Get("kind")
	ns := strings.TrimSpace(r.URL.Query().Get("namespace"))
	name := r.URL.Query().Get("name")
	if kind == "" || name == "" {
		writeError(w, http.StatusBadRequest, "kind and name query parameters are required")
		return
	}
	if !u.IsAdmin() {
		if isClusterScopedKind(kind) || ns == "" {
			writeError(w, http.StatusForbidden, "cluster-scoped resource deletion requires admin role")
			return
		}
		if !u.CanAccessNamespace(ns) {
			writeError(w, http.StatusForbidden, "access denied for namespace "+ns)
			return
		}
	}
	if err := s.active().DeleteResource(r.Context(), kind, ns, name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleScaleWorkload(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Replicas  int32  `json:"replicas"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" || body.Namespace == "" {
		writeError(w, http.StatusBadRequest, "kind, namespace, name, and replicas are required")
		return
	}
	if _, ns, ok := s.requireNamespaceWrite(w, r, body.Namespace); !ok {
		return
	} else {
		body.Namespace = ns
	}
	if body.Replicas < 0 || body.Replicas > 250 {
		writeError(w, http.StatusBadRequest, "replicas must be between 0 and 250")
		return
	}
	if err := s.active().ScaleWorkload(r.Context(), body.Kind, body.Namespace, body.Name, body.Replicas); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"scaled": true, "replicas": body.Replicas})
}

func (s *Server) handleRestartWorkload(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" || body.Namespace == "" {
		writeError(w, http.StatusBadRequest, "kind, namespace, and name are required")
		return
	}
	if _, ns, ok := s.requireNamespaceWrite(w, r, body.Namespace); !ok {
		return
	} else {
		body.Namespace = ns
	}
	if err := s.active().RestartWorkload(r.Context(), body.Kind, body.Namespace, body.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"restarted": true})
}

func (s *Server) handleTriggerChaos(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	msg, err := s.active().TriggerChaos(r.Context(), queryNamespace(r))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": msg})
}
