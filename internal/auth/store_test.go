package auth

import (
	"path/filepath"
	"testing"
)

func TestStoreNamespaceRBACAndPersistence(t *testing.T) {
	usersPath := filepath.Join(t.TempDir(), "users.json")

	s, err := NewStore(usersPath, "admin", "rootpass")
	if err != nil {
		t.Fatalf("NewStore error: %v", err)
	}
	if !s.Enabled() {
		t.Fatalf("expected store to be enabled")
	}

	// Create namespace-scoped developer and viewer
	if _, err := s.Upsert("alice", "alice-pw", RoleDeveloper, []string{"team-alpha", "staging-*"}); err != nil {
		t.Fatalf("Upsert alice error: %v", err)
	}
	if _, err := s.Upsert("bob", "bob-pw", RoleViewer, []string{"default"}); err != nil {
		t.Fatalf("Upsert bob error: %v", err)
	}

	alice, ok := s.Authenticate("alice", "alice-pw")
	if !ok {
		t.Fatalf("expected alice to authenticate")
	}
	if !alice.CanAccessNamespace("team-alpha") || !alice.CanAccessNamespace("staging-eu") {
		t.Fatalf("expected alice to access team-alpha and staging-eu")
	}
	if alice.CanAccessNamespace("kube-system") || alice.CanAccessNamespace("production") {
		t.Fatalf("alice must not access kube-system or production")
	}
	if !alice.CanWrite() || alice.IsAdmin() {
		t.Fatalf("expected alice to be writable non-admin")
	}

	bob, ok := s.Authenticate("bob", "bob-pw")
	if !ok || bob.CanWrite() || !bob.CanAccessNamespace("default") || bob.CanAccessNamespace("team-alpha") {
		t.Fatalf("unexpected bob permissions: %+v", bob)
	}

	// Reload from disk and verify persistence
	s2, err := NewStore(usersPath, "", "")
	if err != nil {
		t.Fatalf("reload NewStore error: %v", err)
	}
	if _, ok := s2.Authenticate("alice", "alice-pw"); !ok {
		t.Fatalf("expected persisted alice login after reload")
	}
}
