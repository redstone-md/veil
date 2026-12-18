package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/users"
)

// localUsers are a server's own users as `veil user` keeps them: alice with
// a quota, an expiry and usage in a period that began 40 days ago, bob
// revoked.
func localUsers(now time.Time) []*users.User {
	expires := now.Add(48 * time.Hour).Truncate(time.Second)
	seen := now.Add(-time.Hour).Truncate(time.Second)
	period := now.Add(-40 * 24 * time.Hour).Truncate(time.Second)
	quota := int64(1000)
	return []*users.User{
		{ID: "u-alice", Name: "alice", PubkeyB64: "pk-alice", CreatedAt: period.Add(-time.Hour),
			ExpiresAt: &expires, QuotaBytesPerMonth: &quota, UsedBytesCurrentMonth: 400, QuotaPeriodStart: period,
			LastSeen: &seen, Status: users.StatusActive, Notes: "vip", Tags: []string{"team"}},
		{ID: "u-bob", Name: "bob", PubkeyB64: "pk-bob", CreatedAt: period, QuotaPeriodStart: period,
			Status: users.StatusRevoked},
	}
}

func TestImportLocalUsersKeepsWhatTheServerHeld(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Now()
	local := localUsers(now)
	group := defaultGroup(t, s)
	if err := s.ImportLocalUsers(ctx, local, group, now); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListUsers(ctx, AllWorkspaces())
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(list); !slices.Equal(got, []string{"u-alice", "u-bob"}) {
		t.Fatalf("panel users %v, want the server's IDs", got)
	}
	for _, u := range list {
		if !slices.Equal(u.Groups, []string{group}) || u.Workspace != DefaultWorkspace {
			t.Errorf("%s: groups %v in %q, want the default group", u.Name, u.Groups, u.Workspace)
		}
		if u.DeviceLimit == nil || *u.DeviceLimit != 0 {
			t.Errorf("%s: device limit %v, want unlimited as on the server", u.Name, u.DeviceLimit)
		}
		if u.ResetStrategy != ResetRolling30 {
			t.Errorf("%s: reset %q, want rolling_30 as on the server", u.Name, u.ResetStrategy)
		}
	}

	alice, want := list[0], local[0]
	if alice.PubkeyB64 != want.PubkeyB64 || !alice.CreatedAt.Equal(want.CreatedAt) ||
		!alice.ExpiresAt.Equal(*want.ExpiresAt) || *alice.Quota != *want.QuotaBytesPerMonth ||
		alice.Used != want.UsedBytesCurrentMonth || !alice.LastSeen.Equal(*want.LastSeen) ||
		alice.Note != want.Notes || !slices.Equal(alice.Tags, want.Tags) || alice.Status != users.StatusActive {
		t.Errorf("alice = %+v, want the server's %+v", alice, want)
	}
	// The server's period began 40 days ago, so the current one began 30
	// days after it.
	if start := want.QuotaPeriodStart.Add(30 * 24 * time.Hour); !alice.PeriodStart.Equal(start) {
		t.Errorf("alice's period starts %v, want %v", alice.PeriodStart, start)
	}
	if bob := list[1]; bob.Status != users.StatusRevoked {
		t.Errorf("bob is %s, want revoked", bob.Status)
	}
}

func TestImportLocalUsersLeavesAPanelWithUsersAlone(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	mustUser(t, s, "carol", nil)
	err := s.ImportLocalUsers(ctx, localUsers(time.Now()), defaultGroup(t, s), time.Now())
	if !errors.Is(err, ErrPanelHasUsers) {
		t.Fatalf("import into a panel with users: %v, want ErrPanelHasUsers", err)
	}
	if n, err := s.CountUsers(ctx, AllWorkspaces()); err != nil || n != 1 {
		t.Fatalf("panel holds %d users (%v), want carol alone", n, err)
	}
}
