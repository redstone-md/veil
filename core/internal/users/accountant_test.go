package users

import (
	"context"
	"testing"
	"time"
)

// statusWithin returns the user's status once it equals want, or the last
// status seen when wait runs out. The accountant writes status
// asynchronously, so a test has to give it time either way.
func statusWithin(t *testing.T, s *Store, id string, want Status, wait time.Duration) Status {
	t.Helper()
	deadline := time.Now().Add(wait)
	for {
		u, err := s.GetUser(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if u.Status == want || time.Now().After(deadline) {
			return u.Status
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func crossQuota(t *testing.T, s *Store, id string) {
	t.Helper()
	u, err := s.GetUser(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	acc := NewAccountant(s, u, nil)
	if acc.QuotaExceeded() {
		t.Fatal("session starts over quota")
	}
	acc.Add("up", 200)
	if !acc.QuotaExceeded() {
		t.Fatal("crossing the quota did not stop forwarding")
	}
}

// A standalone node keeps its own users, so a crossing is written to the store.
func TestAccountantMarksStandaloneUserOverQuota(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	u, err := s.CreateUser(ctx, "bob", "kb")
	if err != nil {
		t.Fatal(err)
	}
	quota := int64(1000)
	if err := s.SetQuota(ctx, u.ID, &quota); err != nil {
		t.Fatal(err)
	}
	accumulateAndFlush(t, s, u.ID, 900)
	crossQuota(t, s, u.ID)
	if got := statusWithin(t, s, u.ID, StatusQuotaExceeded, 2*time.Second); got != StatusQuotaExceeded {
		t.Fatalf("status = %s, want quota_exceeded", got)
	}
}

// On a node joined to a panel only the panel writes user status: the session
// is cut here, and the panel marks the user from the usage this node reports.
// A status written locally would never be sent back, and would lock the user
// out of this node after the monthly reset.
func TestAccountantLeavesStatusToThePanelOnReplica(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	quota := int64(1000)
	if _, err := s.ApplyReplica(ctx, true, []ReplicaUser{
		{ID: "u1", Name: "alice", PubkeyB64: "k1", Status: StatusActive, QuotaBytesPerMonth: &quota, UsedBytes: 900},
	}, nil, 1); err != nil {
		t.Fatal(err)
	}
	crossQuota(t, s, "u1")
	if got := statusWithin(t, s, "u1", StatusQuotaExceeded, 300*time.Millisecond); got != StatusActive {
		t.Fatalf("status = %s, want active until the panel says otherwise", got)
	}
}
