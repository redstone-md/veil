package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// A user, a user's devices or a group read, changed or deleted through a
// scope that does not hold its workspace is ErrNotFound (a device list is
// empty) and stays as it was, as if it did not exist; through a scope that
// holds it, the call goes through.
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
	if _, err := s.RecordDevices(ctx, "node-a", []panelsync.DeviceSeen{{UserID: u.ID, ID: "d1"}}, time.Now()); err != nil {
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
	if ds, err := s.ListDevices(ctx, outside, u.ID); err != nil || len(ds) != 0 {
		t.Errorf("list devices outside: %v, %v, want none", ds, err)
	}
	if err := s.RemoveDevice(ctx, outside, u.ID, "d1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove device outside: %v, want ErrNotFound", err)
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
	if ds, err := s.ListDevices(ctx, home, u.ID); err != nil || len(ds) != 1 {
		t.Errorf("list devices inside: %v, %v, want d1", ds, err)
	}
	if err := s.RemoveDevice(ctx, home, u.ID, "d1"); err != nil {
		t.Errorf("remove device inside: %v", err)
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
