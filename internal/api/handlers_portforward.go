package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/zetnix/zetnix/internal/driver"
	"github.com/zetnix/zetnix/internal/portforward"
)

func (s *Server) handleListPortForwards(w http.ResponseWriter, r *http.Request) {
	u := s.currentUser(r)
	if s.forwards == nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"forwards":   []driver.PortForwardRule{},
			"persistent": false,
		})
		return
	}
	rules := filterByNamespace(s.forwards.List(), u, func(x driver.PortForwardRule) string { return x.Namespace })
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"forwards":   rules,
		"persistent": s.forwards.Persistent(),
	})
}

func (s *Server) handleCreatePortForward(w http.ResponseWriter, r *http.Request) {
	if s.forwards == nil {
		writeError(w, http.StatusServiceUnavailable, "port-forward manager not initialized")
		return
	}
	var body struct {
		TargetKind string `json:"targetKind"`
		Namespace  string `json:"namespace"`
		TargetName string `json:"targetName"`
		TargetPort int    `json:"targetPort"`
		ListenAddr string `json:"listenAddr"`
		ListenPort int    `json:"listenPort"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid port-forward payload")
		return
	}

	u, ns, ok := s.requireNamespaceWrite(w, r, body.Namespace)
	if !ok {
		return
	}
	if !u.IsAdmin() && body.ListenPort > 0 && body.ListenPort < 1024 {
		writeError(w, http.StatusForbidden, "binding privileged ports (<1024) requires admin role")
		return
	}

	rule, err := s.forwards.Create(portforward.CreateRequest{
		TargetKind: body.TargetKind,
		Namespace:  ns,
		TargetName: body.TargetName,
		TargetPort: body.TargetPort,
		ListenAddr: body.ListenAddr,
		ListenPort: body.ListenPort,
		CreatedBy:  u.Username,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rule)
}

func (s *Server) handleDeletePortForward(w http.ResponseWriter, r *http.Request) {
	if s.forwards == nil {
		writeError(w, http.StatusServiceUnavailable, "port-forward manager not initialized")
		return
	}
	u, ok := s.requireWrite(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "port forward id is required")
		return
	}
	existing, found := s.forwards.Get(id)
	if !found {
		writeError(w, http.StatusNotFound, "port forward not found")
		return
	}
	if !u.CanAccessNamespace(existing.Namespace) {
		writeError(w, http.StatusForbidden, "access denied for namespace "+existing.Namespace)
		return
	}
	if err := s.forwards.Delete(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
