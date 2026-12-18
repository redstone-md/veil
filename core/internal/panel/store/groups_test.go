package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

// A panel upgraded from v3 keeps working unchanged: every user and node lands
// in one "Default" group, which new users also get. Every node owes a full
// snapshot and every user is at a new revision, so a node upgraded first,
// which already synced from the old panel without groups, limits or
// devices, gets them.
func TestMigrationPutsEverythingInDefault(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "panel.db")
	old, err := sqlitedb.Open(path, migrations[:3])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `
INSERT INTO users (id, name, pubkey_b64, privkey_sealed, created_at, status, revision)
VALUES ('u1', 'alice', 'pk-a', x'00', 1, 'active', 1), ('u2', 'bob', 'pk-b', x'00', 2, 'active', 2);
UPDATE meta SET value = 2 WHERE key = 'revision';
INSERT INTO nodes (id, name, created_at, secret_hash) VALUES ('n1', 'de-1', 1, x'00');`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	groups, err := s.ListGroups(ctx, AllWorkspaces())
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Name != "Default" {
		t.Fatalf("groups = %+v, want one Default", groups)
	}
	def := groups[0].ID
	us, err := s.ListUsers(ctx, AllWorkspaces())
	if err != nil {
		t.Fatal(err)
	}
	if len(us) != 2 {
		t.Fatalf("users = %d, want 2", len(us))
	}
	for _, u := range us {
		if !slices.Equal(u.Groups, []string{def}) {
			t.Errorf("user %s groups = %v, want [%s]", u.Name, u.Groups, def)
		}
	}
	nodes, err := s.ListNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || !slices.Equal(nodes[0].GroupIDs, []string{def}) || !nodes[0].FullSync {
		t.Fatalf("nodes = %+v, want n1 in %s owing a full sync", nodes, def)
	}
	changed, _, rev, err := s.Changes(ctx, 2, nodes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if rev <= 2 || len(changed) != 2 {
		t.Errorf("changes since revision 2: %d users at revision %d, want both users at a later one", len(changed), rev)
	}
	d, err := s.GetDefaults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if d != (Defaults{GroupID: def, DeviceLimit: 3, ResetStrategy: ResetMonth, AuditRetentionDays: DefaultAuditRetentionDays, UsageHourlyDays: DefaultUsageHourlyDays, UsageDailyDays: DefaultUsageDailyDays}) {
		t.Errorf("defaults = %+v, want {%s 3}", d, def)
	}
}

func TestDeleteGroupWithNodesIsRefused(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Now()
	g, err := s.CreateGroup(ctx, "Germany", "", now)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := s.CreateJoinToken(ctx, "de-1", g.ID, time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	n, _, err := s.RedeemJoinToken(ctx, secret, now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(n.GroupIDs, []string{g.ID}) {
		t.Fatalf("joined node groups = %v, want [%s]", n.GroupIDs, g.ID)
	}

	if err := s.DeleteGroup(ctx, AllWorkspaces(), g.ID); !errors.Is(err, ErrGroupNotEmpty) {
		t.Fatalf("delete group with a node: %v, want ErrGroupNotEmpty", err)
	}
	if err := s.DeleteNode(ctx, n.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteGroup(ctx, AllWorkspaces(), g.ID); err != nil {
		t.Fatalf("delete emptied group: %v", err)
	}
}

// Deleting a group takes its users out of it at a new revision and drops the
// join tokens still waiting to bring a node into it. The default group stays.
func TestDeleteGroupReleasesMembersAndWaitingNodes(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Now()
	def := defaultGroup(t, s)
	g, err := s.CreateGroup(ctx, "Finland", "", now)
	if err != nil {
		t.Fatal(err)
	}
	u := mustUser(t, s, "alice", nil)
	if err := setGroups(s, u.ID, def, g.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateJoinToken(ctx, "fi-1", g.ID, time.Hour, now); err != nil {
		t.Fatal(err)
	}
	before, err := s.GetUser(ctx, AllWorkspaces(), u.ID)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteGroup(ctx, AllWorkspaces(), def); !errors.Is(err, ErrDefaultGroup) {
		t.Fatalf("delete default group: %v, want ErrDefaultGroup", err)
	}
	if err := s.DeleteGroup(ctx, AllWorkspaces(), g.ID); err != nil {
		t.Fatal(err)
	}
	after, err := s.GetUser(ctx, AllWorkspaces(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(after.Groups, []string{def}) || after.Revision <= before.Revision {
		t.Errorf("member after delete: groups %v rev %d, want [%s] above %d", after.Groups, after.Revision, def, before.Revision)
	}
	if pending, err := s.PendingJoinTokens(ctx, now); err != nil || len(pending) != 0 {
		t.Errorf("pending tokens = %v, %v; want none", pending, err)
	}
}

func TestNewUserGetsDefaultGroup(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	d, err := s.GetDefaults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	u := mustUser(t, s, "alice", nil)
	if !slices.Equal(u.Groups, []string{d.GroupID}) {
		t.Errorf("created user groups = %v, want [%s]", u.Groups, d.GroupID)
	}
	got, err := s.GetUser(ctx, AllWorkspaces(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Groups, []string{d.GroupID}) {
		t.Errorf("stored user groups = %v, want [%s]", got.Groups, d.GroupID)
	}
}

// setGroups replaces a user's groups through UpdateUser.
func setGroups(s *Store, id string, groups ...string) error {
	_, err := s.UpdateUser(context.Background(), AllWorkspaces(), id, time.Now(), func(u *User) error {
		u.Groups = groups
		return nil
	})
	return err
}

// Changing a user's groups changes what nodes must hold, so it takes a new
// revision, in the same write as the user's other changes. An edit that
// leaves Groups alone keeps them, and one naming an unknown group writes
// nothing.
func TestUpdateUserSetsGroups(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "alice", nil)
	g, err := s.CreateGroup(ctx, "Finland", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.UpdateUser(ctx, AllWorkspaces(), u.ID, time.Now(), func(u *User) error {
		u.Groups, u.Name = []string{g.ID}, "alice-fi"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Groups, []string{g.ID}) || got.Name != "alice-fi" || got.Revision <= u.Revision {
		t.Errorf("after the update: groups %v name %q rev %d, want [%s] alice-fi above %d",
			got.Groups, got.Name, got.Revision, g.ID, u.Revision)
	}
	kept, err := s.UpdateUser(ctx, AllWorkspaces(), u.ID, time.Now(), func(u *User) error { u.Name = "alice"; return nil })
	if err != nil || !slices.Equal(kept.Groups, []string{g.ID}) {
		t.Fatalf("an edit leaving groups alone: groups %v, %v; want [%s]", kept.Groups, err, g.ID)
	}
	if _, err := s.UpdateUser(ctx, AllWorkspaces(), u.ID, time.Now(), func(u *User) error {
		u.Groups, u.Name = []string{"grp-missing"}, "nobody"
		return nil
	}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown group: %v, want ErrNotFound", err)
	}
	if after, err := s.GetUser(ctx, AllWorkspaces(), u.ID); err != nil || after.Name != "alice" || !slices.Equal(after.Groups, []string{g.ID}) {
		t.Errorf("a refused update wrote %+v, %v", after, err)
	}
}

func TestSetNodeGroupsRequestsFullSync(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	n := mustJoin(t, s)
	g, err := s.CreateGroup(ctx, "Finland", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetNodeGroups(ctx, n.ID, []string{g.ID, defaultGroup(t, s)}); err != nil {
		t.Fatal(err)
	}
	want := slices.Sorted(slices.Values([]string{defaultGroup(t, s), g.ID}))
	if got := nodeAt(t, s); !slices.Equal(slices.Sorted(slices.Values(got.GroupIDs)), want) || !got.FullSync {
		t.Errorf("node = %+v, want in both groups with FullSync", got)
	}
	if err := s.ClearFullSync(ctx, n.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNodeGroups(ctx, n.ID, []string{g.ID, defaultGroup(t, s)}); err != nil || nodeAt(t, s).FullSync {
		t.Errorf("the same groups again: %v, FullSync %v; want no new snapshot", err, nodeAt(t, s).FullSync)
	}
	if err := s.SetNodeGroups(ctx, n.ID, nil); !errors.Is(err, ErrNoGroups) {
		t.Errorf("no groups: %v, want ErrNoGroups", err)
	}
	if err := s.SetNodeGroups(ctx, n.ID, []string{"grp-nope"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown group: %v, want ErrNotFound", err)
	}
	if got := nodeAt(t, s); len(got.GroupIDs) != 2 {
		t.Errorf("a refused change left groups %v", got.GroupIDs)
	}
}

// A node in two groups gets the users of both; a user in neither is dropped.
func TestChangesServesEveryGroupOfTheNode(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	n := mustJoin(t, s)
	fi, err := s.CreateGroup(ctx, "Finland", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	se, err := s.CreateGroup(ctx, "Sweden", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	def := mustUser(t, s, "def", nil)
	fin := mustUser(t, s, "fin", nil)
	swe := mustUser(t, s, "swe", nil)
	if err := setGroups(s, fin.ID, fi.ID); err != nil {
		t.Fatal(err)
	}
	if err := setGroups(s, swe.ID, se.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNodeGroups(ctx, n.ID, []string{defaultGroup(t, s), fi.ID}); err != nil {
		t.Fatal(err)
	}
	changed, _, _, err := s.Changes(ctx, 0, n.ID)
	if err != nil || !slices.Equal(ids(changed), []string{def.ID, fin.ID}) {
		t.Fatalf("Changes = %v, %v; want %s and %s", ids(changed), err, def.ID, fin.ID)
	}
	if err := s.DeleteGroup(ctx, AllWorkspaces(), fi.ID); !errors.Is(err, ErrGroupNotEmpty) {
		t.Errorf("delete a group a node is in: %v, want ErrGroupNotEmpty", err)
	}
}

// nodeAt returns the only node.
func nodeAt(t *testing.T, s *Store) Node {
	t.Helper()
	nodes, err := s.ListNodes(context.Background())
	if err != nil || len(nodes) != 1 {
		t.Fatalf("nodes = %+v, %v", nodes, err)
	}
	return nodes[0]
}

// A snapshot is owed until the node confirms one answered after its last
// change of groups: an answer from before the change, or a confirmation of
// an answer a newer change superseded, changes nothing.
func TestFullSyncOwedUntilConfirmed(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	n := mustJoin(t, s)
	fi, err := s.CreateGroup(ctx, "Finland", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_, _, before, err := s.Changes(ctx, 0, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetNodeGroups(ctx, n.ID, []string{fi.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.FullSyncAnswered(ctx, n.ID, before); err != nil {
		t.Fatal(err)
	}
	if got := nodeAt(t, s); !got.FullSync || got.FullSyncRev != 0 {
		t.Fatalf("after an answer read before the change: %+v, want owed and unanswered", got)
	}
	_, _, answered, err := s.Changes(ctx, 0, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FullSyncAnswered(ctx, n.ID, answered); err != nil {
		t.Fatal(err)
	}
	if got := nodeAt(t, s); !got.FullSync || got.FullSyncRev != answered {
		t.Fatalf("after answering: %+v, want owed, answered at %d", got, answered)
	}
	if err := s.SetNodeGroups(ctx, n.ID, []string{defaultGroup(t, s)}); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearFullSync(ctx, n.ID, answered); err != nil {
		t.Fatal(err)
	}
	if got := nodeAt(t, s); !got.FullSync || got.FullSyncRev != 0 {
		t.Fatalf("after confirming a superseded answer: %+v, want owed and unanswered", got)
	}
	_, _, last, err := s.Changes(ctx, 0, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FullSyncAnswered(ctx, n.ID, last); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearFullSync(ctx, n.ID, last); err != nil {
		t.Fatal(err)
	}
	if got := nodeAt(t, s); got.FullSync {
		t.Fatalf("after confirming: %+v, want in sync", got)
	}
}

func TestChangesFiltersByGroup(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	fi, err := s.CreateGroup(ctx, "Finland", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	n := mustJoin(t, s)
	in := mustUser(t, s, "in", nil)
	out := mustUser(t, s, "out", nil)
	if err := setGroups(s, out.ID, fi.ID); err != nil {
		t.Fatal(err)
	}
	changed, deleted, _, err := s.Changes(ctx, 0, n.ID)
	if err != nil || !slices.Equal(ids(changed), []string{in.ID}) || len(deleted) != 0 {
		t.Fatalf("full Changes = %v, %v, %v; want only %s", ids(changed), deleted, err, in.ID)
	}
	changed, deleted, _, err = s.Changes(ctx, in.Revision, n.ID)
	if err != nil || len(changed) != 0 || !slices.Equal(deleted, []string{out.ID}) {
		t.Fatalf("incremental Changes = %v, %v, %v; want %s deleted", ids(changed), deleted, err, out.ID)
	}
}
