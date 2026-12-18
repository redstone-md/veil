package store

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// mustLimitedUser creates a user whose device limit overrides the default.
func mustLimitedUser(t *testing.T, s *Store, name string, limit int) User {
	t.Helper()
	u, err := s.CreateUser(context.Background(), User{
		Name: name, PubkeyB64: "pk-" + name, PrivkeySealed: []byte("sealed-" + name), DeviceLimit: &limit,
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func deviceIDs(t *testing.T, s *Store, userID string) []string {
	t.Helper()
	ds, err := s.ListDevices(context.Background(), AllWorkspaces(), userID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range ds {
		out = append(out, d.ID)
	}
	return out
}

func TestRecordDevicesEnforcesLimit(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustLimitedUser(t, s, "alice", 2)
	now := time.Unix(1_800_000_000, 0)

	rejected, err := s.RecordDevices(ctx, "node-a", []panelsync.DeviceSeen{
		{UserID: u.ID, ID: "d1", Name: "Pixel 8", SeenAt: now.Unix()},
		{UserID: u.ID, ID: "d2", Name: "iPhone", SeenAt: now.Unix()},
	}, now)
	if err != nil || len(rejected) != 0 {
		t.Fatalf("first two devices: rejected %v, err %v", rejected, err)
	}

	rejected, err = s.RecordDevices(ctx, "node-b", []panelsync.DeviceSeen{
		{UserID: u.ID, ID: "d3", Name: "Laptop", SeenAt: now.Unix()},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if want := []panelsync.DeviceRef{{UserID: u.ID, ID: "d3"}}; !slices.Equal(rejected, want) {
		t.Errorf("third device: rejected %v, want %v", rejected, want)
	}
	if got := deviceIDs(t, s, u.ID); !slices.Equal(got, []string{"d1", "d2"}) {
		t.Errorf("devices = %v, want [d1 d2]", got)
	}

	later := now.Add(time.Hour)
	rejected, err = s.RecordDevices(ctx, "node-b", []panelsync.DeviceSeen{
		{UserID: u.ID, ID: "d1", Name: "Pixel 8 Pro", SeenAt: later.Unix()},
	}, later)
	if err != nil || len(rejected) != 0 {
		t.Fatalf("known device: rejected %v, err %v", rejected, err)
	}
	ds, err := s.ListDevices(ctx, AllWorkspaces(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := Device{UserID: u.ID, ID: "d1", Name: "Pixel 8 Pro", LastNodeID: "node-b", FirstSeen: now.Unix(), LastSeen: later.Unix()}
	if ds[0] != want {
		t.Errorf("d1 = %+v, want %+v", ds[0], want)
	}
}

func TestUnlimitedUserTakesAnyDevices(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustLimitedUser(t, s, "alice", 0)
	var seen []panelsync.DeviceSeen
	for _, id := range []string{"d1", "d2", "d3", "d4", "d5"} {
		seen = append(seen, panelsync.DeviceSeen{UserID: u.ID, ID: id, Name: id})
	}
	rejected, err := s.RecordDevices(ctx, "node-a", seen, time.Now())
	if err != nil || len(rejected) != 0 {
		t.Fatalf("rejected %v, err %v", rejected, err)
	}
	if got := deviceIDs(t, s, u.ID); len(got) != 5 {
		t.Errorf("devices = %v, want 5", got)
	}
}

func TestRemoveDeviceFreesSlotAndBumpsRevision(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustLimitedUser(t, s, "alice", 1)
	now := time.Now()
	if _, err := s.RecordDevices(ctx, "node-a", []panelsync.DeviceSeen{{UserID: u.ID, ID: "d1", Name: "Pixel"}}, now); err != nil {
		t.Fatal(err)
	}
	before, err := s.GetUser(ctx, AllWorkspaces(), u.ID)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.RemoveDevice(ctx, AllWorkspaces(), u.ID, "d1"); err != nil {
		t.Fatal(err)
	}
	after, err := s.GetUser(ctx, AllWorkspaces(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision <= before.Revision {
		t.Errorf("revision %d after removal, want above %d", after.Revision, before.Revision)
	}
	rejected, err := s.RecordDevices(ctx, "node-a", []panelsync.DeviceSeen{{UserID: u.ID, ID: "d2", Name: "iPhone"}}, now)
	if err != nil || len(rejected) != 0 {
		t.Fatalf("device after removal: rejected %v, err %v", rejected, err)
	}
	if got := deviceIDs(t, s, u.ID); !slices.Equal(got, []string{"d2"}) {
		t.Errorf("devices = %v, want [d2]", got)
	}
}

// DeviceCounts counts the devices of every user in scope at once, leaving
// out users without devices and users of other workspaces.
func TestDeviceCountsByScope(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	alice, bob := mustLimitedUser(t, s, "alice", 0), mustLimitedUser(t, s, "bob", 0)
	mustLimitedUser(t, s, "carol", 0)
	w, _ := mustWorkspace(t, s, "acme", WorkspaceQuota{})
	dave, err := s.CreateUser(ctx, User{Name: "dave", PubkeyB64: "pk-dave", PrivkeySealed: []byte("k"), Workspace: w.ID})
	if err != nil {
		t.Fatal(err)
	}
	var seen []panelsync.DeviceSeen
	for _, d := range []struct{ user, id string }{{alice.ID, "a1"}, {alice.ID, "a2"}, {bob.ID, "b1"}, {dave.ID, "d1"}} {
		seen = append(seen, panelsync.DeviceSeen{UserID: d.user, ID: d.id, Name: d.id})
	}
	if _, err := s.RecordDevices(ctx, "node-a", seen, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := s.DeviceCounts(ctx, InWorkspaces(DefaultWorkspace))
	if want := map[string]int{alice.ID: 2, bob.ID: 1}; err != nil || !maps.Equal(got, want) {
		t.Errorf("counts = %v, %v; want %v", got, err, want)
	}
}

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
