package auth

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Role controls what actions a user can perform within their permitted namespaces.
type Role string

const (
	RoleAdmin     Role = "admin"
	RoleDeveloper Role = "developer"
	RoleViewer    Role = "viewer"
)

// User represents a Zetnix console user with role and namespace permissions.
type User struct {
	Username     string    `json:"username"`
	PasswordHash string    `json:"passwordHash"`
	Role         Role      `json:"role"`
	Namespaces   []string  `json:"namespaces"`
	CreatedAt    time.Time `json:"createdAt"`
}

// UserView is the safe public representation of a User (without password hash).
type UserView struct {
	Username   string    `json:"username"`
	Role       Role      `json:"role"`
	Namespaces []string  `json:"namespaces"`
	CreatedAt  time.Time `json:"createdAt"`
}

// View converts User to UserView.
func (u User) View() UserView {
	ns := make([]string, len(u.Namespaces))
	copy(ns, u.Namespaces)
	return UserView{
		Username:   u.Username,
		Role:       u.Role,
		Namespaces: ns,
		CreatedAt:  u.CreatedAt,
	}
}

// IsAdmin returns true if the user has cluster-admin privileges.
func (u User) IsAdmin() bool {
	return u.Role == RoleAdmin
}

// CanWrite returns true if the user can mutate resources (apply YAML, scale, restart, delete, exec).
func (u User) CanWrite() bool {
	return u.Role == RoleAdmin || u.Role == RoleDeveloper
}

// CanAccessNamespace checks whether the user is permitted to access the given namespace.
func (u User) CanAccessNamespace(ns string) bool {
	if u.Role == RoleAdmin {
		return true
	}
	if ns == "" {
		return false
	}
	for _, pattern := range u.Namespaces {
		if pattern == "*" || pattern == ns {
			return true
		}
		if strings.HasSuffix(pattern, "*") {
			prefix := strings.TrimSuffix(pattern, "*")
			if strings.HasPrefix(ns, prefix) {
				return true
			}
		}
	}
	return false
}

// Store manages authenticated users and optional JSON file persistence.
type Store struct {
	mu            sync.RWMutex
	filePath      string
	users         map[string]User
	bootstrapUser string
	bootstrapPass string
}

// NewStore initializes a Store from an optional JSON file and optional bootstrap admin credentials.
func NewStore(filePath, bootstrapUser, bootstrapPass string) (*Store, error) {
	s := &Store{
		filePath:      strings.TrimSpace(filePath),
		users:         make(map[string]User),
		bootstrapUser: strings.TrimSpace(bootstrapUser),
		bootstrapPass: bootstrapPass,
	}
	if s.bootstrapUser == "" {
		s.bootstrapUser = "admin"
	}

	if s.filePath != "" {
		if err := s.loadFromDisk(); err != nil {
			return nil, err
		}
	}

	// Ensure bootstrap admin exists if auth-pass was configured and user isn't in store yet.
	if s.bootstrapPass != "" {
		if _, exists := s.users[s.bootstrapUser]; !exists {
			hash, err := bcrypt.GenerateFromPassword([]byte(s.bootstrapPass), bcrypt.DefaultCost)
			if err != nil {
				return nil, fmt.Errorf("hash bootstrap password: %w", err)
			}
			s.users[s.bootstrapUser] = User{
				Username:     s.bootstrapUser,
				PasswordHash: string(hash),
				Role:         RoleAdmin,
				Namespaces:   []string{"*"},
				CreatedAt:    time.Now().UTC(),
			}
			if s.filePath != "" {
				if err := s.saveLocked(); err != nil {
					return nil, err
				}
			}
		}
	}

	return s, nil
}

// Enabled reports whether at least one user is configured (enabling the login gate).
func (s *Store) Enabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.users) > 0
}

// Persistent reports whether user changes are persisted to a JSON file on disk.
func (s *Store) Persistent() bool {
	return s.filePath != ""
}

// Authenticate verifies username and password and returns the matching User.
func (s *Store) Authenticate(username, password string) (User, bool) {
	s.mu.RLock()
	u, ok := s.users[strings.TrimSpace(username)]
	s.mu.RUnlock()
	if !ok {
		return User{}, false
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return User{}, false
	}
	return u, true
}

// MatchesToken checks whether a bearer token matches the bootstrap admin password.
func (s *Store) MatchesToken(token string) (User, bool) {
	if s.bootstrapPass == "" || token == "" {
		return User{}, false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(s.bootstrapPass)) != 1 {
		return User{}, false
	}
	if u, ok := s.Get(s.bootstrapUser); ok {
		return u, true
	}
	return User{Username: s.bootstrapUser, Role: RoleAdmin, Namespaces: []string{"*"}}, true
}

// Get retrieves a user by username.
func (s *Store) Get(username string) (User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[username]
	return u, ok
}

// List returns all users sorted by username.
func (s *Store) List() []UserView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]UserView, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u.View())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}

// Upsert creates or updates a user with role and namespace bindings.
func (s *Store) Upsert(username, password string, role Role, namespaces []string) (UserView, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return UserView{}, fmt.Errorf("username is required")
	}
	switch role {
	case RoleAdmin, RoleDeveloper, RoleViewer:
	default:
		return UserView{}, fmt.Errorf("invalid role %q (must be admin, developer, or viewer)", role)
	}

	cleanedNS := normalizeNamespaces(role, namespaces)
	if role != RoleAdmin && len(cleanedNS) == 0 {
		return UserView{}, fmt.Errorf("non-admin users must have at least one allowed namespace")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	existing, exists := s.users[username]
	if !exists && password == "" {
		return UserView{}, fmt.Errorf("password is required when creating a new user")
	}

	// Prevent demoting the very last admin.
	if exists && existing.Role == RoleAdmin && role != RoleAdmin && s.adminCountLocked() <= 1 {
		return UserView{}, fmt.Errorf("cannot demote the last admin user")
	}

	hash := existing.PasswordHash
	if password != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return UserView{}, fmt.Errorf("hash password: %w", err)
		}
		hash = string(h)
	}

	created := existing.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}

	u := User{
		Username:     username,
		PasswordHash: hash,
		Role:         role,
		Namespaces:   cleanedNS,
		CreatedAt:    created,
	}
	s.users[username] = u

	if s.filePath != "" {
		if err := s.saveLocked(); err != nil {
			return UserView{}, err
		}
	}
	return u.View(), nil
}

// Delete removes a user, preventing removal of the last admin.
func (s *Store) Delete(username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	u, exists := s.users[username]
	if !exists {
		return fmt.Errorf("user %q not found", username)
	}
	if u.Role == RoleAdmin && s.adminCountLocked() <= 1 {
		return fmt.Errorf("cannot delete the last admin user")
	}
	delete(s.users, username)

	if s.filePath != "" {
		return s.saveLocked()
	}
	return nil
}

func (s *Store) adminCountLocked() int {
	n := 0
	for _, u := range s.users {
		if u.Role == RoleAdmin {
			n++
		}
	}
	return n
}

func normalizeNamespaces(role Role, namespaces []string) []string {
	if role == RoleAdmin {
		return []string{"*"}
	}
	seen := make(map[string]bool)
	out := make([]string, 0, len(namespaces))
	for _, raw := range namespaces {
		ns := strings.TrimSpace(raw)
		if ns != "" && !seen[ns] {
			seen[ns] = true
			out = append(out, ns)
		}
	}
	sort.Strings(out)
	return out
}

func (s *Store) loadFromDisk() error {
	raw, err := os.ReadFile(s.filePath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read users file %s: %w", s.filePath, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var list []User
	if err := json.Unmarshal(raw, &list); err != nil {
		return fmt.Errorf("parse users file %s: %w", s.filePath, err)
	}
	for _, u := range list {
		if u.Username != "" {
			s.users[u.Username] = u
		}
	}
	return nil
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.filePath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create users directory: %w", err)
		}
	}
	list := make([]User, 0, len(s.users))
	for _, u := range s.users {
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Username < list[j].Username })

	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write users file: %w", err)
	}
	return os.Rename(tmp, s.filePath)
}
