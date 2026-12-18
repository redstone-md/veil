package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A user or group read, changed or deleted through a scope that does not
// hold its workspace is ErrNotFound and stays as it was, as if it did not
// exist; through a scope that holds it, the call goes through.
func TestObjectCallsKeepToTheirScope(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	other, err := s.CreateWorkspace(ctx, "other", WorkspaceQuota{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	u := mustUser(t, s, "alice", nil)
	g, err := s.CreateGroup(ctx, "de", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	outside := InWorkspaces(other.ID)

	if _, err := s.GetUser(ctx, outside, u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get outside: %v, want ErrNotFound", err)
	}
	if _, err := s.UpdateUser(ctx, outside, u.ID, time.Now(), func(u *User) error { u.Name = "eve"; return nil }); !errors.Is(err, ErrNotFound) {
		t.Errorf("update outside: %v, want ErrNotFound", err)
	}
	if _, err := s.ResetUsage(ctx, outside, u.ID, time.Now()); !errors.Is(err, ErrNotFound) {
		t.Errorf("reset usage outside: %v, want ErrNotFound", err)
	}
	if err := s.DeleteUser(ctx, outside, u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete outside: %v, want ErrNotFound", err)
	}
	if err := s.RenameGroup(ctx, outside, g.ID, "fr"); !errors.Is(err, ErrNotFound) {
		t.Errorf("rename group outside: %v, want ErrNotFound", err)
	}
	if err := s.DeleteGroup(ctx, outside, g.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete group outside: %v, want ErrNotFound", err)
	}

	home := InWorkspaces(DefaultWorkspace)
	if got, err := s.GetUser(ctx, home, u.ID); err != nil || got.Name != "alice" {
		t.Fatalf("get inside: %+v, %v", got, err)
	}
	if err := s.RenameGroup(ctx, home, g.ID, "fr"); err != nil {
		t.Errorf("rename group inside: %v", err)
	}
	if err := s.DeleteGroup(ctx, home, g.ID); err != nil {
		t.Errorf("delete group inside: %v", err)
	}
	if err := s.DeleteUser(ctx, home, u.ID); err != nil {
		t.Errorf("delete inside: %v", err)
	}
}
