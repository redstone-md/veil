package users

import (
	"context"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "u.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func sorted(ids []string) []string {
	out := append([]string(nil), ids...)
	sort.Strings(out)
	return out
}

func TestApplyReplicaFullReplacesUsers(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	old, err := s.CreateUser(ctx, "old", "k-old")
	if err != nil {
		t.Fatal(err)
	}
	changed, err := s.ApplyReplica(ctx, true, []ReplicaUser{
		{ID: "u1", Name: "alice", PubkeyB64: "k1", Status: StatusActive, UsedBytes: 100},
	}, nil, 7)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "u1" || list[0].Name != "alice" || list[0].UsedBytesCurrentMonth != 100 {
		t.Fatalf("unexpected users: %+v", list)
	}
	rev, err := s.Revision(ctx)
	if err != nil || rev != 7 {
		t.Fatalf("Revision = %d, %v; want 7", rev, err)
	}
	want := sorted([]string{"u1", old.ID})
	if got := sorted(changed); !reflect.DeepEqual(got, want) {
		t.Fatalf("changed = %v; want %v", got, want)
	}
}

func TestApplyReplicaDeltaUpsertsAndDeletes(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	if _, err := s.ApplyReplica(ctx, true, []ReplicaUser{
		{ID: "u1", Name: "alice", PubkeyB64: "k1", Status: StatusActive},
		{ID: "u2", Name: "bob", PubkeyB64: "k2", Status: StatusActive},
	}, nil, 1); err != nil {
		t.Fatal(err)
	}
	changed, err := s.ApplyReplica(ctx, false, []ReplicaUser{
		{ID: "u2", Name: "bob", PubkeyB64: "k2", Status: StatusRevoked},
	}, []string{"u1"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "u2" || list[0].Status != StatusRevoked {
		t.Fatalf("unexpected users: %+v", list)
	}
	if got, want := sorted(changed), []string{"u1", "u2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("changed = %v; want %v", got, want)
	}
}

func TestApplyReplicaUnchangedUserNotReported(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	rec := ReplicaUser{ID: "u1", Name: "alice", PubkeyB64: "k1", Status: StatusActive}
	if _, err := s.ApplyReplica(ctx, true, []ReplicaUser{rec}, nil, 1); err != nil {
		t.Fatal(err)
	}
	rec.UsedBytes = 500 // usage alone is not a change worth re-checking sessions for
	changed, err := s.ApplyReplica(ctx, false, []ReplicaUser{rec}, nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 0 {
		t.Fatalf("changed = %v; want none", changed)
	}
}

func accumulateAndFlush(t *testing.T, s *Store, id string, n int64) {
	t.Helper()
	s.AccumulateBytes(id, n)
	if _, err := s.FlushAccumulator(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func seedU1(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.ApplyReplica(context.Background(), true, []ReplicaUser{
		{ID: "u1", Name: "alice", PubkeyB64: "k1", Status: StatusActive, UsedBytes: 100},
	}, nil, 1); err != nil {
		t.Fatal(err)
	}
}

func TestUsageBatchSurvivesUntilAcked(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	seedU1(t, s)

	accumulateAndFlush(t, s, "u1", 300)
	b, err := s.TakeUsageBatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b.Seq != 1 || !reflect.DeepEqual(b.Bytes, map[string]int64{"u1": 300}) {
		t.Fatalf("first batch = %+v", b)
	}

	accumulateAndFlush(t, s, "u1", 50)
	b, err = s.TakeUsageBatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b.Seq != 1 || !reflect.DeepEqual(b.Bytes, map[string]int64{"u1": 300}) {
		t.Fatalf("unacked batch not resent: %+v", b)
	}

	if err := s.AckUsageBatch(ctx, 1); err != nil {
		t.Fatal(err)
	}
	b, err = s.TakeUsageBatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b.Seq != 2 || !reflect.DeepEqual(b.Bytes, map[string]int64{"u1": 50}) {
		t.Fatalf("second batch = %+v", b)
	}

	if err := s.AckUsageBatch(ctx, 2); err != nil {
		t.Fatal(err)
	}
	b, err = s.TakeUsageBatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b.Bytes != nil {
		t.Fatalf("expected empty batch, got %+v", b)
	}
}

func TestUsageBatchPersistsAcrossReopen(t *testing.T) {
	ctx := context.Background()
	s, path := openTemp(t)
	seedU1(t, s)
	accumulateAndFlush(t, s, "u1", 300)
	if _, err := s.TakeUsageBatch(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s2.Close() })
	b, err := s2.TakeUsageBatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b.Seq != 1 || !reflect.DeepEqual(b.Bytes, map[string]int64{"u1": 300}) {
		t.Fatalf("batch after reopen = %+v", b)
	}
}

func TestApplyReplicaKeepsUnreportedInLocalUsage(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	seedU1(t, s)
	accumulateAndFlush(t, s, "u1", 40)
	if _, err := s.ApplyReplica(ctx, false, []ReplicaUser{
		{ID: "u1", Name: "alice", PubkeyB64: "k1", Status: StatusActive, UsedBytes: 100},
	}, nil, 2); err != nil {
		t.Fatal(err)
	}
	u, err := s.GetUser(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if u.UsedBytesCurrentMonth != 140 {
		t.Fatalf("used = %d; want 140", u.UsedBytesCurrentMonth)
	}
}

func TestApplyReplicaCountsOutboxInLocalUsage(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	seedU1(t, s)
	accumulateAndFlush(t, s, "u1", 40)
	if _, err := s.TakeUsageBatch(ctx); err != nil { // 40 now sits in the outbox
		t.Fatal(err)
	}
	if _, err := s.ApplyReplica(ctx, false, []ReplicaUser{
		{ID: "u1", Name: "alice", PubkeyB64: "k1", Status: StatusActive, UsedBytes: 100},
	}, nil, 2); err != nil {
		t.Fatal(err)
	}
	u, err := s.GetUser(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if u.UsedBytesCurrentMonth != 140 {
		t.Fatalf("used = %d; want 140", u.UsedBytesCurrentMonth)
	}
}

func TestRebaseUsageSeqRenumbersPendingBatchAndCounter(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	seedU1(t, s)

	accumulateAndFlush(t, s, "u1", 300)
	if b, err := s.TakeUsageBatch(ctx); err != nil || b.Seq != 1 {
		t.Fatalf("first batch = %+v, %v", b, err)
	}
	if err := s.RebaseUsageSeq(ctx, 10); err != nil {
		t.Fatal(err)
	}
	b, err := s.TakeUsageBatch(ctx)
	if err != nil || b.Seq != 10 || b.Bytes["u1"] != 300 {
		t.Fatalf("rebased batch = %+v, %v; want seq 10 with 300 bytes", b, err)
	}
	// A batch already above the floor keeps its number.
	if err := s.RebaseUsageSeq(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.TakeUsageBatch(ctx); b.Seq != 10 {
		t.Fatalf("batch renumbered to %d, want to stay 10", b.Seq)
	}
	if err := s.AckUsageBatch(ctx, 10); err != nil {
		t.Fatal(err)
	}
	accumulateAndFlush(t, s, "u1", 7)
	if b, err := s.TakeUsageBatch(ctx); err != nil || b.Seq != 11 {
		t.Fatalf("next batch = %+v, %v; want seq 11", b, err)
	}
}

// The panel's monthly reset arrives as a lower used figure. Sessions opened
// before it count from last month's figure, so the user is reported as
// changed and the node closes them; a figure that holds or grows is not.
func TestApplyReplicaReportsUsageReset(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	rec := ReplicaUser{ID: "u1", Name: "alice", PubkeyB64: "k1", Status: StatusActive, UsedBytes: 900}
	if _, err := s.ApplyReplica(ctx, true, []ReplicaUser{rec}, nil, 1); err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct {
		used int64
		want []string
	}{{900, nil}, {950, nil}, {0, []string{"u1"}}} {
		rec.UsedBytes = c.used
		changed, err := s.ApplyReplica(ctx, false, []ReplicaUser{rec}, nil, int64(i+2))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(changed, c.want) {
			t.Fatalf("used %d: changed = %v; want %v", c.used, changed, c.want)
		}
	}
}

// Joining a panel, perhaps a different one, starts the replica over: the
// stored revision goes back to 0 so the first poll is a full snapshot, and
// the store counts as a replica before that poll lands.
func TestBeginReplicaForcesFullSnapshot(t *testing.T) {
	ctx := context.Background()
	s, path := openTemp(t)
	if s.Replica() {
		t.Fatal("new store is a replica")
	}
	if err := s.BeginReplica(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.Replica() {
		t.Fatal("store is not a replica after BeginReplica")
	}
	seedU1(t, s)
	if err := s.BeginReplica(ctx); err != nil {
		t.Fatal(err)
	}
	if rev, err := s.Revision(ctx); err != nil || rev != 0 {
		t.Fatalf("revision = %d, %v; want 0", rev, err)
	}
	_ = s.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !s.Replica() {
		t.Fatal("replica flag lost on reopen")
	}
}

// Moving to another panel drops the old panel's users and the usage not yet
// reported to it: none of them may connect while the new panel has not
// answered. The store starts over as the new panel's replica.
func TestSwitchReplicaDropsTheOldPanelsUsers(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	seedU1(t, s)
	accumulateAndFlush(t, s, "u1", 300)
	if _, err := s.TakeUsageBatch(ctx); err != nil {
		t.Fatal(err)
	}

	if err := s.SwitchReplica(ctx); err != nil {
		t.Fatal(err)
	}
	if list, err := s.ListUsers(ctx); err != nil || len(list) != 0 {
		t.Fatalf("users = %v, %v; want none", list, err)
	}
	if b, err := s.TakeUsageBatch(ctx); err != nil || b.Bytes != nil {
		t.Fatalf("usage batch = %+v, %v; want nothing to report", b, err)
	}
	if rev, err := s.Revision(ctx); err != nil || rev != 0 || !s.Replica() {
		t.Fatalf("revision %d, %v, replica %v; want 0 and a replica", rev, err, s.Replica())
	}
}

// The replica keeps each user's groups, device limit and accepted devices.
// Those change without touching live sessions: the panel resends a user each
// time it accepts one of their devices, and that must not cut the others.
func TestApplyReplicaKeepsAccessWithoutChangingUsers(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	u := ReplicaUser{ID: "u1", Name: "alice", PubkeyB64: "k1", Status: StatusActive}
	if _, err := s.ApplyReplica(ctx, true, []ReplicaUser{u}, nil, 1); err != nil {
		t.Fatal(err)
	}
	u.Access = Access{Groups: []string{"g2", "g1"}, DeviceLimit: 2, Devices: []string{"aa", "bb"}}
	changed, err := s.ApplyReplica(ctx, false, []ReplicaUser{u}, nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 0 {
		t.Fatalf("changed = %v, want none", changed)
	}
	got, err := s.GetUser(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Access, u.Access) {
		t.Fatalf("access = %+v, want %+v", got.Access, u.Access)
	}
}
