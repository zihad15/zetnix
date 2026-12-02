package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zetnix/zetnix/internal/auth"
	"github.com/zetnix/zetnix/internal/config"
	"github.com/zetnix/zetnix/internal/driver"
	"github.com/zetnix/zetnix/internal/driver/demo"
	"github.com/zetnix/zetnix/web"
)

func TestAPIRoutesWithDemoDriver(t *testing.T) {
	d := demo.New()
	mgr := driver.NewManager(d, "demo", "", func(activeID string) []driver.ClusterContext {
		return []driver.ClusterContext{{
			ID: "demo", Name: "demo-sandbox", Cluster: "zetnix-demo-cluster", Mode: driver.ModeDemo, Active: activeID == "demo",
		}}
	})
	uiFS, err := web.DistFS()
	if err != nil {
		t.Fatalf("expected embedded web.DistFS(): %v", err)
	}
	h := NewServer(config.Config{AllowKubeUpload: true}, mgr, uiFS)

	// Embedded React SPA index.html + client-side route fallback
	for _, route := range []string{"/", "/topology", "/workloads"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, route, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<div id=\"root\">") {
			t.Fatalf("expected SPA HTML on %s, got code=%d body=%q", route, rec.Code, rec.Body.String())
		}
	}

	// Health check
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"version":"1.6.0"`) {
		t.Fatalf("expected 200 and version 1.6.0 on health, got code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Consolidated snapshot endpoint
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/snapshot?namespace=production", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on snapshot, got %d", rec.Code)
	}
	var snap clusterSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("unmarshal snapshot failed: %v", err)
	}
	if snap.Overview == nil || snap.Topology == nil || len(snap.Nodes) != 3 || len(snap.HPAs) < 2 || snap.Overview.HPAs != len(snap.HPAs) {
		t.Fatalf("unexpected snapshot payload: overview=%v topo=%v nodes=%d hpas=%d", snap.Overview != nil, snap.Topology != nil, len(snap.Nodes), len(snap.HPAs))
	}

	// HPA list endpoint
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/hpas?namespace=all", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "checkout-api-hpa") {
		t.Fatalf("expected seeded HPAs on /api/v1/hpas, got code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Topology endpoint
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/topology?namespace=production", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on topology, got %d", rec.Code)
	}
	var topo driver.TopologyGraph
	if err := json.Unmarshal(rec.Body.Bytes(), &topo); err != nil {
		t.Fatalf("unmarshal topology failed: %v", err)
	}
	if len(topo.Nodes) == 0 || len(topo.Edges) == 0 {
		t.Fatalf("expected populated topology nodes and edges, got nodes=%d edges=%d", len(topo.Nodes), len(topo.Edges))
	}

	// Scale endpoint
	body := bytes.NewBufferString(`{"kind":"Deployment","namespace":"production","name":"edge-gateway","replicas":4}`)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/workloads/scale", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on scale, got %d: %s", rec.Code, rec.Body.String())
	}

	// SSE Pod logs stream
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pods/staging/ml-recommender-5c4b-r2t8v/logs?follow=false&tail=4", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on logs SSE, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "event: log") || !strings.Contains(rec.Body.String(), "event: done") {
		t.Fatalf("expected SSE log events, got: %s", rec.Body.String())
	}

	// Cluster connect validation
	badConnect := bytes.NewBufferString(`{"kubeconfig":"not: [valid"}`)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/cluster/connect", badConnect))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid kubeconfig, got %d", rec.Code)
	}

	// Built-in demo cluster cannot be disconnected
	discBody := bytes.NewBufferString(`{"id":"demo"}`)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/cluster/disconnect", discBody))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when disconnecting demo, got %d", rec.Code)
	}

	// SSE Watch stream (cancel quickly after ready frame)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/watch?namespace=all", nil).WithContext(ctx)
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "event: ready") {
		t.Fatalf("expected SSE ready event on /api/v1/watch, got: %s", rec.Body.String())
	}
}

func TestBuiltInAuthMiddleware(t *testing.T) {
	d := demo.New()
	mgr := driver.NewManager(d, "demo", "", nil)
	h := NewServer(config.Config{AuthUser: "admin", AuthPass: "super-secret"}, mgr, nil)

	// Unauthenticated snapshot should return 401
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/snapshot", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth cookie, got %d", rec.Code)
	}

	// Health stays open for Kubernetes liveness probes
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/health, got %d", rec.Code)
	}

	// Login issues session cookie
	loginBody := bytes.NewBufferString(`{"username":"admin","password":"super-secret"}`)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", loginBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected session cookie on login")
	}

	// Authenticated request with cookie succeeds
	req := httptest.NewRequest(http.MethodGet, "/api/v1/snapshot", nil)
	req.AddCookie(cookies[0])
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with session cookie, got %d", rec.Code)
	}
}

func TestNamespaceAndRoleRBAC(t *testing.T) {
	d := demo.New()
	mgr := driver.NewManager(d, "demo", "", nil)
	usersFile := t.TempDir() + "/users.json"
	store, err := auth.NewStore(usersFile, "admin", "admin-pass")
	if err != nil {
		t.Fatalf("NewStore error: %v", err)
	}
	h := NewServerWithStore(config.Config{UsersFile: usersFile, AuthUser: "admin", AuthPass: "admin-pass"}, mgr, store, nil)

	login := func(username, password string) *http.Cookie {
		body := bytes.NewBufferString(`{"username":"` + username + `","password":"` + password + `"}`)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", body))
		if rec.Code != http.StatusOK {
			t.Fatalf("login %s failed: code=%d body=%s", username, rec.Code, rec.Body.String())
		}
		cookies := rec.Result().Cookies()
		if len(cookies) == 0 {
			t.Fatalf("no session cookie returned for %s", username)
		}
		return cookies[0]
	}

	reqWithCookie := func(method, path, payload string, c *http.Cookie) *httptest.ResponseRecorder {
		var bodyReader *bytes.Buffer
		if payload != "" {
			bodyReader = bytes.NewBufferString(payload)
		} else {
			bodyReader = &bytes.Buffer{}
		}
		req := httptest.NewRequest(method, path, bodyReader)
		if c != nil {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	adminCookie := login("admin", "admin-pass")

	// Admin creates a developer locked to "staging" and a viewer locked to "production"
	if rec := reqWithCookie(http.MethodPost, "/api/v1/users",
		`{"username":"alice","password":"alice-pass","role":"developer","namespaces":["staging"]}`, adminCookie); rec.Code != http.StatusOK {
		t.Fatalf("create alice failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := reqWithCookie(http.MethodPost, "/api/v1/users",
		`{"username":"bob","password":"bob-pass","role":"viewer","namespaces":["production"]}`, adminCookie); rec.Code != http.StatusOK {
		t.Fatalf("create bob failed: %d %s", rec.Code, rec.Body.String())
	}

	aliceCookie := login("alice", "alice-pass")
	bobCookie := login("bob", "bob-pass")

	// Developer snapshot with namespace=all only returns permitted namespaces ("staging") and no nodes
	rec := reqWithCookie(http.MethodGet, "/api/v1/snapshot?namespace=all", "", aliceCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice snapshot failed: %d %s", rec.Code, rec.Body.String())
	}
	var aliceSnap clusterSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &aliceSnap); err != nil {
		t.Fatalf("unmarshal alice snapshot: %v", err)
	}
	if len(aliceSnap.Nodes) != 0 {
		t.Fatalf("expected 0 nodes for developer, got %d", len(aliceSnap.Nodes))
	}
	if len(aliceSnap.Namespaces) != 1 || aliceSnap.Namespaces[0].Name != "staging" {
		t.Fatalf("expected only [staging] namespaces for alice, got %+v", aliceSnap.Namespaces)
	}
	for _, p := range aliceSnap.Pods {
		if p.Namespace != "staging" {
			t.Fatalf("leaked unauthorized pod namespace %q to alice", p.Namespace)
		}
	}

	// Developer blocked from unauthorized namespaces, cluster-admin endpoints, and user admin API
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/snapshot?namespace=production", ""},
		{http.MethodGet, "/api/v1/hpas?namespace=production", ""},
		{http.MethodGet, "/api/v1/nodes", ""},
		{http.MethodGet, "/api/v1/users", ""},
		{http.MethodPost, "/api/v1/namespaces", `{"name":"team-x"}`},
		{http.MethodPost, "/api/v1/cluster/switch", `{"id":"demo"}`},
		{http.MethodPost, "/api/v1/demo/chaos", ""},
		{http.MethodGet, "/api/v1/pods/production/edge-gateway/logs?follow=false", ""},
		{http.MethodPost, "/api/v1/workloads/scale", `{"kind":"Deployment","namespace":"production","name":"edge-gateway","replicas":2}`},
		{http.MethodPost, "/api/v1/yaml/apply", `{"yaml":"apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: bad\n  namespace: production\ndata:\n  a: b"}`},
		{http.MethodPost, "/api/v1/yaml/apply", `{"yaml":"apiVersion: autoscaling/v2\nkind: HorizontalPodAutoscaler\nmetadata:\n  name: bad-hpa\n  namespace: production\nspec:\n  maxReplicas: 4\n  scaleTargetRef:\n    kind: Deployment\n    name: edge-gateway"}`},
		{http.MethodPost, "/api/v1/yaml/apply", `{"yaml":"apiVersion: v1\nkind: Namespace\nmetadata:\n  name: hack"}`},
	} {
		r := reqWithCookie(tc.method, tc.path, tc.body, aliceCookie)
		if r.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for alice on %s %s, got %d (%s)", tc.method, tc.path, r.Code, r.Body.String())
		}
	}

	// Developer GET /api/v1/hpas?namespace=all only returns permitted staging HPAs
	rec = reqWithCookie(http.MethodGet, "/api/v1/hpas?namespace=all", "", aliceCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for alice on scoped /api/v1/hpas, got %d", rec.Code)
	}
	var aliceHPAs []driver.HPASummary
	if err := json.Unmarshal(rec.Body.Bytes(), &aliceHPAs); err != nil {
		t.Fatalf("unmarshal alice HPAs: %v", err)
	}
	for _, hpa := range aliceHPAs {
		if hpa.Namespace != "staging" {
			t.Fatalf("leaked unauthorized HPA namespace %q to alice", hpa.Namespace)
		}
	}

	// Developer CAN apply & delete HPA inside permitted "staging"
	rec = reqWithCookie(http.MethodPost, "/api/v1/yaml/apply",
		`{"yaml":"apiVersion: autoscaling/v2\nkind: HorizontalPodAutoscaler\nmetadata:\n  name: staging-ok-hpa\n  namespace: staging\nspec:\n  scaleTargetRef:\n    apiVersion: apps/v1\n    kind: Deployment\n    name: ml-recommender\n  minReplicas: 1\n  maxReplicas: 5"}`, aliceCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected alice to apply HPA in staging, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := reqWithCookie(http.MethodDelete, "/api/v1/resources?kind=HorizontalPodAutoscaler&namespace=staging&name=staging-ok-hpa", "", aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("expected alice to delete HPA in staging, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Developer CAN apply YAML and inspect resources inside permitted "staging"
	rec = reqWithCookie(http.MethodPost, "/api/v1/yaml/apply",
		`{"yaml":"apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: staging-ok\n  namespace: staging\ndata:\n  env: dev"}`, aliceCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected alice to apply ConfigMap in staging, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Viewer CAN read production, CANNOT mutate or exec
	rec = reqWithCookie(http.MethodGet, "/api/v1/snapshot?namespace=production", "", bobCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected bob to read production snapshot, got %d", rec.Code)
	}
	if rec := reqWithCookie(http.MethodGet, "/api/v1/hpas?namespace=production", "", bobCookie); rec.Code != http.StatusOK {
		t.Fatalf("expected bob to read production HPAs, got %d", rec.Code)
	}
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/workloads/scale", `{"kind":"Deployment","namespace":"production","name":"edge-gateway","replicas":2}`},
		{http.MethodPost, "/api/v1/workloads/restart", `{"kind":"Deployment","namespace":"production","name":"edge-gateway"}`},
		{http.MethodDelete, "/api/v1/resources?kind=Deployment&namespace=production&name=edge-gateway", ""},
		{http.MethodDelete, "/api/v1/resources?kind=HorizontalPodAutoscaler&namespace=production&name=checkout-api-hpa", ""},
		{http.MethodPost, "/api/v1/yaml/apply", `{"yaml":"apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: ro\n  namespace: production\ndata:\n  k: v"}`},
		{http.MethodPost, "/api/v1/yaml/apply", `{"yaml":"apiVersion: autoscaling/v2\nkind: HorizontalPodAutoscaler\nmetadata:\n  name: ro-hpa\n  namespace: production\nspec:\n  maxReplicas: 4\n  scaleTargetRef:\n    kind: Deployment\n    name: edge-gateway"}`},
		{http.MethodGet, "/api/v1/pods/production/edge-gateway/exec", ""},
	} {
		r := reqWithCookie(tc.method, tc.path, tc.body, bobCookie)
		if r.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for viewer bob on %s %s, got %d (%s)", tc.method, tc.path, r.Code, r.Body.String())
		}
	}

	// Admin can list and delete users
	rec = reqWithCookie(http.MethodDelete, "/api/v1/users/bob", "", adminCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected admin to delete bob, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Port-Forward RBAC: viewer denied, developer scoped to staging & non-privileged ports
	if rec := reqWithCookie(http.MethodPost, "/api/v1/portforwards",
		`{"targetKind":"Service","namespace":"production","targetName":"checkout-api","targetPort":8080,"listenAddr":"127.0.0.1","listenPort":18330}`,
		aliceCookie); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for alice forwarding unauthorized namespace production, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := reqWithCookie(http.MethodPost, "/api/v1/portforwards",
		`{"targetKind":"Service","namespace":"staging","targetName":"ml-recommender","targetPort":8080,"listenAddr":"127.0.0.1","listenPort":330}`,
		aliceCookie); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for alice binding privileged port <1024, got %d (%s)", rec.Code, rec.Body.String())
	}
	rec = reqWithCookie(http.MethodPost, "/api/v1/portforwards",
		`{"targetKind":"Service","namespace":"staging","targetName":"ml-recommender","targetPort":8080,"listenAddr":"127.0.0.1","listenPort":18330}`,
		aliceCookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for alice forwarding in staging, got %d (%s)", rec.Code, rec.Body.String())
	}
	var pfRule driver.PortForwardRule
	if err := json.Unmarshal(rec.Body.Bytes(), &pfRule); err != nil || pfRule.ID == "" {
		t.Fatalf("unexpected portforward create response: err=%v body=%s", err, rec.Body.String())
	}
	if rec := reqWithCookie(http.MethodDelete, "/api/v1/portforwards/"+pfRule.ID, "", aliceCookie); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting portforward, got %d (%s)", rec.Code, rec.Body.String())
	}
}
