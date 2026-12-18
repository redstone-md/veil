package panel

import (
	"context"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panel/store/storetest"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

var (
	nov = time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	dec = time.Date(2026, 12, 1, 0, 0, 30, 0, time.UTC)
)

func newMaintainPanel(t *testing.T) *Panel {
	t.Helper()
	s := storetest.Open(t)
	return &Panel{Store: s, Secret: []byte("test-secret")}
}

func addUser(t *testing.T, p *Panel, u store.User) store.User {
	t.Helper()
	u.PubkeyB64 = u.Name + "-key"
	u.PrivkeySealed = []byte("sealed")
	out, err := p.Store.CreateUser(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func getUser(t *testing.T, p *Panel, id string) store.User {
	t.Helper()
	u, err := p.Store.GetUser(context.Background(), store.AllWorkspaces(), id)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func maintain(t *testing.T, p *Panel, now time.Time) {
	t.Helper()
	if err := p.Maintain(context.Background(), now); err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestMonthRolloverResetsUsage(t *testing.T) {
	ctx := context.Background()
	p := newMaintainPanel(t)
	maintain(t, p, nov) // records the period
	active := addUser(t, p, store.User{Name: "a", Used: 50, Quota: ptr[int64](100)})
	over := addUser(t, p, store.User{Name: "b", Used: 120, Quota: ptr[int64](100), Status: users.StatusQuotaExceeded})
	revoked := addUser(t, p, store.User{Name: "c", Used: 70, Status: users.StatusRevoked})
	expired := addUser(t, p, store.User{Name: "d", Used: 30, Status: users.StatusExpired, ExpiresAt: ptr(nov.Add(-time.Hour))})
	untouched := addUser(t, p, store.User{Name: "e"})

	secret, err := p.Store.CreateJoinToken(ctx, "n", defaultGroup(t, p.Store), time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	node, _, err := p.Store.RedeemJoinToken(ctx, secret, nov)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Store.RecordPoll(ctx, node.ID, panelsync.PollRequest{Seq: 1, Usage: map[string]int64{active.ID: 5}}, "", nov); err != nil {
		t.Fatal(err)
	}

	maintain(t, p, dec)

	want := map[string]struct {
		status users.Status
		bumped bool
	}{
		active.ID:    {users.StatusActive, true},
		over.ID:      {users.StatusActive, true},
		revoked.ID:   {users.StatusRevoked, true},
		expired.ID:   {users.StatusExpired, true},
		untouched.ID: {users.StatusActive, false},
	}
	before := map[string]int64{active.ID: active.Revision, over.ID: over.Revision, revoked.ID: revoked.Revision, expired.ID: expired.Revision, untouched.ID: untouched.Revision}
	for id, w := range want {
		got := getUser(t, p, id)
		if got.Used != 0 || got.Status != w.status {
			t.Errorf("%s: used=%d status=%s, want 0/%s", got.Name, got.Used, got.Status, w.status)
		}
		if bumped := got.Revision > before[id]; bumped != w.bumped {
			t.Errorf("%s: revision bumped=%v, want %v", got.Name, bumped, w.bumped)
		}
	}
	nodes, err := p.Store.ListNodes(ctx)
	if err != nil || nodes[0].UsedMonth != 0 {
		t.Fatalf("node used_month = %v, %v; want 0", nodes[0].UsedMonth, err)
	}
}

func TestExpiryMarksAndRestores(t *testing.T) {
	ctx := context.Background()
	p := newMaintainPanel(t)
	u := addUser(t, p, store.User{Name: "a", ExpiresAt: ptr(nov.Add(-time.Minute))})

	maintain(t, p, nov)
	if got := getUser(t, p, u.ID); got.Status != users.StatusExpired || got.Revision <= u.Revision {
		t.Fatalf("after expiry: status=%s rev=%d (was %d)", got.Status, got.Revision, u.Revision)
	}

	if _, err := p.Store.UpdateUser(ctx, store.AllWorkspaces(), u.ID, nov, func(u *store.User) error {
		u.ExpiresAt = ptr(nov.Add(7 * 24 * time.Hour))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	maintain(t, p, nov)
	if got := getUser(t, p, u.ID); got.Status != users.StatusActive {
		t.Fatalf("after extending expiry: status=%s, want active", got.Status)
	}
}

func TestMaintainIdempotentWithinMonth(t *testing.T) {
	ctx := context.Background()
	p := newMaintainPanel(t)
	addUser(t, p, store.User{Name: "a", Used: 10, ExpiresAt: ptr(nov.Add(-time.Minute))})
	addUser(t, p, store.User{Name: "b", Used: 10, Quota: ptr[int64](5)})
	maintain(t, p, nov)
	maintain(t, p, dec)

	_, _, rev, err := p.Store.Changes(ctx, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	m, err := p.Store.Maintain(ctx, dec.Add(time.Minute))
	if err != nil || len(m.Changed) != 0 {
		t.Fatalf("second Maintain changed %v, err %v", m.Changed, err)
	}
	if _, _, got, _ := p.Store.Changes(ctx, 0, ""); got != rev {
		t.Fatalf("revision moved %d -> %d", rev, got)
	}
}

func TestMaintainMarksQuotaLoweredBelowUsage(t *testing.T) {
	ctx := context.Background()
	p := newMaintainPanel(t)
	u := addUser(t, p, store.User{Name: "a", Used: 80, Quota: ptr[int64](100)})
	maintain(t, p, nov)
	if got := getUser(t, p, u.ID); got.Status != users.StatusActive {
		t.Fatalf("status = %s, want active", got.Status)
	}
	if _, err := p.Store.UpdateUser(ctx, store.AllWorkspaces(), u.ID, nov, func(u *store.User) error {
		u.Quota = ptr[int64](50)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	maintain(t, p, nov)
	if got := getUser(t, p, u.ID); got.Status != users.StatusQuotaExceeded {
		t.Fatalf("status = %s, want quota_exceeded", got.Status)
	}
}

func TestFirstMaintainKeepsUsage(t *testing.T) {
	p := newMaintainPanel(t)
	u := addUser(t, p, store.User{Name: "a", Used: 42})
	maintain(t, p, dec)
	if got := getUser(t, p, u.ID); got.Used != 42 || got.Revision != u.Revision {
		t.Fatalf("used=%d rev=%d, want 42/%d", got.Used, got.Revision, u.Revision)
	}
}

// Bytes reported after midnight UTC but before the next maintenance tick
// belong to the new month: they must not be added to last month's total,
// zeroed with it, and still show in the new month's per-node figures.
func TestPollAfterMidnightCountsInTheNewMonth(t *testing.T) {
	ctx := context.Background()
	p := newMaintainPanel(t)
	maintain(t, p, nov)
	u := addUser(t, p, store.User{Name: "a", Used: 90, Quota: ptr[int64](100)})
	secret, err := p.Store.CreateJoinToken(ctx, "n", defaultGroup(t, p.Store), time.Hour, nov)
	if err != nil {
		t.Fatal(err)
	}
	node, _, err := p.Store.RedeemJoinToken(ctx, secret, nov)
	if err != nil {
		t.Fatal(err)
	}

	exceeded, err := p.Store.RecordPoll(ctx, node.ID, panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 30}}, "", dec)
	if err != nil {
		t.Fatal(err)
	}
	if len(exceeded) != 0 {
		t.Fatalf("last month's total crossed the quota with this month's bytes: %v", exceeded)
	}
	maintain(t, p, dec)
	if got := getUser(t, p, u.ID); got.Used != 30 || got.Status != users.StatusActive {
		t.Fatalf("used=%d status=%s, want 30/active", got.Used, got.Status)
	}
	nodes, err := p.Store.ListNodes(ctx)
	if err != nil || nodes[0].UsedMonth != 30 {
		t.Fatalf("node used_month = %d, %v; want 30", nodes[0].UsedMonth, err)
	}
}

// A clock that steps back into an earlier month does not reset usage again;
// Maintain reports it once and re-stamps the period, so the real next month
// still resets.
func TestClockSteppingBackIsReportedNotReset(t *testing.T) {
	ctx := context.Background()
	p := newMaintainPanel(t)
	maintain(t, p, dec)
	u := addUser(t, p, store.User{Name: "a", Used: 50})

	m, err := p.Store.Maintain(ctx, nov)
	if err != nil {
		t.Fatal(err)
	}
	if m.RewoundFrom != 202612 || len(m.Changed) != 0 {
		t.Fatalf("Maintain = %+v; want the rewind from 202612 reported and nothing changed", m)
	}
	if got := getUser(t, p, u.ID); got.Used != 50 {
		t.Fatalf("used = %d, want 50", got.Used)
	}
	if m, err := p.Store.Maintain(ctx, nov); err != nil || m.RewoundFrom != 0 {
		t.Fatalf("second Maintain = %+v, %v; want the rewind reported once", m, err)
	}
}
