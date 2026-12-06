package user

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/users"
)

func TestMutatingCommandsRefusedOnPanelManagedNode(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "users.db")
	s, err := users.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyReplica(ctx, true, nil, nil, 3); err != nil {
		t.Fatal(err)
	}
	s.Close()

	err = Command().Run(ctx, []string{"user", "add", "--db", db, "--name", "bob"})
	if err == nil || !strings.Contains(err.Error(), "managed by a panel") {
		t.Fatalf("add: got %v, want panel-managed refusal", err)
	}
	if err := Command().Run(ctx, []string{"user", "list", "--db", db}); err != nil {
		t.Fatalf("list: %v", err)
	}
}

// A node joined to a panel that has no users yet has applied revision 0.
// It is panel-managed all the same: a user added here would be deleted by
// the next full sync without a word.
func TestMutatingCommandsRefusedRightAfterJoining(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "users.db")
	s, err := users.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BeginReplica(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyReplica(ctx, true, nil, nil, 0); err != nil {
		t.Fatal(err)
	}
	s.Close()

	err = Command().Run(ctx, []string{"user", "add", "--db", db, "--name", "bob"})
	if err == nil || !strings.Contains(err.Error(), "managed by a panel") {
		t.Fatalf("add: got %v, want panel-managed refusal", err)
	}
}
