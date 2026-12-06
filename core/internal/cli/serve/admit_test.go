package serve

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/redstone-md/veil/core/internal/auth"
	"github.com/redstone-md/veil/core/internal/users"
)

func newAdmitServer(t *testing.T) (*server, *users.User) {
	t.Helper()
	store, err := users.Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	u, err := store.CreateUser(context.Background(), "alice", "key-a")
	if err != nil {
		t.Fatal(err)
	}
	return &server{store: store, sessions: users.NewSessions()}, u
}

// A poll can revoke, delete or re-key a user between the handshake's auth
// check and the session's registration, too late for the poll to close it.
// admit registers first and then checks the user again, so such a session
// never starts.
func TestAdmitRefusesUserChangedDuringHandshake(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		change func(*testing.T, *users.Store, string)
	}{
		{"deleted", func(t *testing.T, s *users.Store, id string) {
			if err := s.DeleteUser(ctx, id); err != nil {
				t.Fatal(err)
			}
		}},
		{"re-keyed", func(t *testing.T, s *users.Store, id string) {
			if err := s.RegenKey(ctx, id, "key-b"); err != nil {
				t.Fatal(err)
			}
		}},
		{"revoked", func(t *testing.T, s *users.Store, id string) {
			if err := s.SetStatus(ctx, id, users.StatusRevoked); err != nil {
				t.Fatal(err)
			}
		}},
		{"unreadable", func(t *testing.T, s *users.Store, _ string) { s.Close() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, u := newAdmitServer(t)
			c.change(t, s.store, u.ID)
			_, _, err := s.admit(ctx, &auth.Result{UserID: u.ID, Name: u.Name}, "key-a", func() {}, nil)
			if err == nil {
				t.Fatal("session admitted")
			}
			if n := s.sessions.Count(); n != 0 {
				t.Fatalf("%d sessions left registered", n)
			}
		})
	}
}

func TestAdmitRegistersActiveUser(t *testing.T) {
	s, u := newAdmitServer(t)
	acc, remove, err := s.admit(context.Background(), &auth.Result{UserID: u.ID, Name: u.Name}, "key-a", func() {}, nil)
	if err != nil || acc == nil {
		t.Fatalf("admit = %v, %v; want an accountant", acc, err)
	}
	if s.sessions.Count() != 1 {
		t.Fatal("session not registered")
	}
	remove()
	if s.sessions.Count() != 0 {
		t.Fatal("session still registered after remove")
	}
}
