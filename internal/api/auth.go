package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	yamlutil "k8s.io/apimachinery/pkg/util/yaml"

	"github.com/zetnix/zetnix/internal/auth"
)

const sessionCookieName = "zetnix_session"

type userContextKey struct{}

var clusterScopedKinds = map[string]bool{
	"apiservice":                     true,
	"certificatesigningrequest":      true,
	"clusterissuer":                  true,
	"clusterrole":                    true,
	"clusterrolebinding":             true,
	"clustersecretstore":             true,
	"csidriver":                      true,
	"csinode":                        true,
	"customresourcedefinition":       true,
	"flowschema":                     true,
	"ingressclass":                   true,
	"mutatingwebhookconfiguration":   true,
	"namespace":                      true,
	"node":                           true,
	"persistentvolume":               true,
	"priorityclass":                  true,
	"prioritylevelconfiguration":     true,
	"project":                        true,
	"runtimeclass":                   true,
	"securitycontextconstraints":     true,
	"storageclass":                   true,
	"validatingwebhookconfiguration": true,
	"volumeattachment":               true,
	"volumesnapshotclass":            true,
}

func isClusterScopedKind(kind string) bool {
	return clusterScopedKinds[strings.ToLower(strings.TrimSpace(kind))]
}

func newAuthSecret() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}

func anonymousAdminUser() auth.User {
	return auth.User{
		Username:   "anonymous",
		Role:       auth.RoleAdmin,
		Namespaces: []string{"*"},
	}
}

func (s *Server) authEnabled() bool {
	return s.users != nil && s.users.Enabled()
}

func (s *Server) signSession(user string, exp time.Time) string {
	encUser := base64.RawURLEncoding.EncodeToString([]byte(user))
	payload := fmt.Sprintf("%s.%d", encUser, exp.Unix())
	mac := hmac.New(sha256.New, s.authSecret)
	mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	return payload + "." + sig
}

func (s *Server) verifySessionUser(token string) (string, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", false
	}
	payload := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, s.authSecret)
	mac.Write([]byte(payload))
	expectedSig := mac.Sum(nil)
	gotSig, err := hex.DecodeString(parts[2])
	if err != nil || !hmac.Equal(gotSig, expectedSig) {
		return "", false
	}
	expUnix, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() >= expUnix {
		return "", false
	}
	rawUser, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || len(rawUser) == 0 {
		return "", false
	}
	return string(rawUser), true
}

func (s *Server) authenticateRequest(r *http.Request) (auth.User, bool) {
	if !s.authEnabled() {
		return anonymousAdminUser(), true
	}
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		if username, ok := s.verifySessionUser(cookie.Value); ok {
			if u, found := s.users.Get(username); found {
				return u, true
			}
		}
	}
	if authHeader := r.Header.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
		token := strings.TrimPrefix(authHeader, "Bearer ")
		if u, ok := s.users.MatchesToken(token); ok {
			return u, true
		}
	}
	return auth.User{}, false
}

func (s *Server) currentUser(r *http.Request) auth.User {
	if !s.authEnabled() {
		return anonymousAdminUser()
	}
	if u, ok := r.Context().Value(userContextKey{}).(auth.User); ok && u.Username != "" {
		return u
	}
	return auth.User{}
}

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	u := s.currentUser(r)
	if !u.IsAdmin() {
		writeError(w, http.StatusForbidden, "admin role required")
		return auth.User{}, false
	}
	return u, true
}

func (s *Server) requireWrite(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	u := s.currentUser(r)
	if !u.CanWrite() {
		writeError(w, http.StatusForbidden, "read-only role cannot modify resources")
		return auth.User{}, false
	}
	return u, true
}

func (s *Server) requireNamespaceRead(w http.ResponseWriter, r *http.Request, ns string) (auth.User, string, bool) {
	u := s.currentUser(r)
	ns = strings.TrimSpace(ns)
	if ns == "" {
		ns = "all"
	}
	if ns != "all" && !u.CanAccessNamespace(ns) {
		writeError(w, http.StatusForbidden, "access denied for namespace "+ns)
		return auth.User{}, "", false
	}
	return u, ns, true
}

func (s *Server) requireNamespaceWrite(w http.ResponseWriter, r *http.Request, ns string) (auth.User, string, bool) {
	u, ok := s.requireWrite(w, r)
	if !ok {
		return auth.User{}, "", false
	}
	ns = strings.TrimSpace(ns)
	if ns == "" || ns == "all" {
		if !u.IsAdmin() {
			writeError(w, http.StatusForbidden, "explicit permitted namespace is required")
			return auth.User{}, "", false
		}
	} else if !u.CanAccessNamespace(ns) {
		writeError(w, http.StatusForbidden, "access denied for namespace "+ns)
		return auth.User{}, "", false
	}
	return u, ns, true
}

func scopeQueryNamespace(u auth.User, ns string) string {
	if ns == "all" && !u.IsAdmin() && len(u.Namespaces) == 1 && !strings.Contains(u.Namespaces[0], "*") {
		return u.Namespaces[0]
	}
	return ns
}

func filterByNamespace[T any](items []T, u auth.User, getNS func(T) string) []T {
	if u.IsAdmin() {
		if items == nil {
			return []T{}
		}
		return items
	}
	out := make([]T, 0, len(items))
	for _, item := range items {
		if u.CanAccessNamespace(getNS(item)) {
			out = append(out, item)
		}
	}
	return out
}

type yamlCheckError struct {
	status int
	msg    string
}

func (e yamlCheckError) Error() string { return e.msg }

func validateApplyYAMLAccess(u auth.User, rawYAML string) error {
	if u.IsAdmin() {
		return nil
	}
	dec := yamlutil.NewYAMLOrJSONDecoder(bytes.NewReader([]byte(rawYAML)), 4096)
	docsCount := 0

	var inspectDoc func(obj map[string]interface{}) error
	inspectDoc = func(obj map[string]interface{}) error {
		kind, _ := obj["kind"].(string)
		kind = strings.TrimSpace(kind)
		if strings.EqualFold(kind, "List") {
			items, _ := obj["items"].([]interface{})
			for _, rawItem := range items {
				if itemMap, ok := rawItem.(map[string]interface{}); ok {
					if err := inspectDoc(itemMap); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if kind == "" {
			return yamlCheckError{status: http.StatusBadRequest, msg: "YAML document missing 'kind'"}
		}
		if isClusterScopedKind(kind) {
			return yamlCheckError{status: http.StatusForbidden, msg: fmt.Sprintf("cluster-scoped kind %q requires admin role", kind)}
		}
		meta, _ := obj["metadata"].(map[string]interface{})
		ns, _ := meta["namespace"].(string)
		ns = strings.TrimSpace(ns)
		if ns == "" {
			return yamlCheckError{status: http.StatusForbidden, msg: fmt.Sprintf("%s manifest requires metadata.namespace for non-admin users", kind)}
		}
		if !u.CanAccessNamespace(ns) {
			return yamlCheckError{status: http.StatusForbidden, msg: fmt.Sprintf("access denied for namespace %q", ns)}
		}
		return nil
	}

	for {
		var rawObj map[string]interface{}
		if err := dec.Decode(&rawObj); err != nil {
			if err == io.EOF {
				break
			}
			return yamlCheckError{status: http.StatusBadRequest, msg: fmt.Sprintf("decode YAML document: %v", err)}
		}
		if len(rawObj) == 0 {
			continue
		}
		docsCount++
		if err := inspectDoc(rawObj); err != nil {
			return err
		}
	}
	if docsCount == 0 {
		return yamlCheckError{status: http.StatusBadRequest, msg: "no valid YAML documents found"}
	}
	return nil
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	persistent := s.users != nil && s.users.Persistent()
	if !s.authEnabled() {
		u := anonymousAdminUser()
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"authRequired":      false,
			"authenticated":     true,
			"user":              u.Username,
			"role":              u.Role,
			"allowedNamespaces": u.Namespaces,
			"persistentUsers":   persistent,
		})
		return
	}
	u, ok := s.authenticateRequest(r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"authRequired":      true,
			"authenticated":     false,
			"user":              "",
			"allowedNamespaces": []string{},
			"persistentUsers":   persistent,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"authRequired":      true,
		"authenticated":     true,
		"user":              u.Username,
		"role":              u.Role,
		"allowedNamespaces": u.Namespaces,
		"persistentUsers":   persistent,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if !s.authEnabled() {
		u := anonymousAdminUser()
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"authenticated":     true,
			"user":              u.Username,
			"role":              u.Role,
			"allowedNamespaces": u.Namespaces,
		})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid login payload")
		return
	}

	u, ok := s.users.Authenticate(body.Username, body.Password)
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	exp := time.Now().UTC().Add(7 * 24 * time.Hour)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    s.signSession(u.Username, exp),
		Path:     "/",
		Expires:  exp,
		MaxAge:   int((7 * 24 * time.Hour).Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
	})

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"authenticated":     true,
		"user":              u.Username,
		"role":              u.Role,
		"allowedNamespaces": u.Namespaces,
		"persistentUsers":   s.users.Persistent(),
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	if s.users == nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{"users": []auth.UserView{}, "persistent": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"users":      s.users.List(),
		"persistent": s.users.Persistent(),
	})
}

func (s *Server) handleUpsertUser(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	if s.users == nil {
		writeError(w, http.StatusBadRequest, "user store not initialized")
		return
	}
	var body struct {
		Username   string    `json:"username"`
		Password   string    `json:"password"`
		Role       auth.Role `json:"role"`
		Namespaces []string  `json:"namespaces"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid user payload")
		return
	}
	view, err := s.users.Upsert(body.Username, body.Password, body.Role, body.Namespaces)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"user":       view,
		"users":      s.users.List(),
		"persistent": s.users.Persistent(),
	})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.users == nil {
		writeError(w, http.StatusBadRequest, "user store not initialized")
		return
	}
	username := strings.TrimSpace(r.PathValue("username"))
	if username == "" {
		writeError(w, http.StatusBadRequest, "username is required")
		return
	}
	if strings.EqualFold(username, actor.Username) {
		writeError(w, http.StatusBadRequest, "cannot delete active logged-in user")
		return
	}
	if err := s.users.Delete(username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"deleted":    true,
		"users":      s.users.List(),
		"persistent": s.users.Persistent(),
	})
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.authEnabled() {
			ctx := context.WithValue(r.Context(), userContextKey{}, anonymousAdminUser())
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		path := r.URL.Path
		if !strings.HasPrefix(path, "/api/") ||
			path == "/api/v1/health" ||
			path == "/api/v1/auth/status" ||
			path == "/api/v1/auth/login" ||
			path == "/api/v1/auth/logout" {
			next.ServeHTTP(w, r)
			return
		}
		u, ok := s.authenticateRequest(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey{}, u)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
