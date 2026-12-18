package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// UserDeviceIDs answers for many users at once what ListDevices answers
// for each, in the same order, and leaves out users without devices.
func TestUserDeviceIDsMatchesListDevices(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	a, b, idle := mustUser(t, s, "alice", nil), mustUser(t, s, "bob", nil), mustUser(t, s, "carol", nil)
	now := time.Unix(1_800_000_000, 0)
	if _, err := s.RecordDevices(ctx, "node-a", []panelsync.DeviceSeen{
		{UserID: a.ID, ID: "d2", SeenAt: now.Unix()},
		{UserID: b.ID, ID: "d9", SeenAt: now.Unix()},
		{UserID: a.ID, ID: "d1", SeenAt: now.Unix() + 60},
	}, now); err != nil {
		t.Fatal(err)
	}
	got, err := s.UserDeviceIDs(ctx, []string{a.ID, b.ID, idle.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []User{a, b} {
		if want := deviceIDs(t, s, u.ID); !slices.Equal(got[u.ID], want) {
			t.Errorf("%s: %v, want %v", u.Name, got[u.ID], want)
		}
	}
	if _, ok := got[idle.ID]; ok || len(got) != 2 {
		t.Errorf("devices = %v, want alice's and bob's only", got)
	}
}
