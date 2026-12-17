package store

import (
	"context"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// Two polls in one hour add to the same hourly bucket of the user and of
// the node; a poll past the hour starts the next bucket. The fleet series
// and the all-time counter count every byte once.
func TestPollsFillHourlyBuckets(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "u", nil)
	n := mustJoin(t, s)
	base := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	for i, p := range []struct {
		at    time.Time
		bytes int64
	}{
		{base.Add(5 * time.Minute), 100},
		{base.Add(50 * time.Minute), 200},
		{base.Add(70 * time.Minute), 400},
	} {
		req := panelsync.PollRequest{Seq: int64(i + 1), Usage: map[string]int64{u.ID: p.bytes}}
		if _, err := s.RecordPoll(ctx, n.ID, req, "", p.at); err != nil {
			t.Fatal(err)
		}
	}
	now := base.Add(90 * time.Minute)
	want := []UsageBucket{{base.Unix(), 300}, {base.Add(time.Hour).Unix(), 400}}
	for _, c := range []struct {
		scope UsageScope
		id    string
	}{{UsageUser, u.ID}, {UsageNode, n.ID}, {UsageFleet, ""}} {
		got, err := s.UsageSeries(ctx, c.scope, c.id, base, now, time.Hour)
		if err != nil || len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
			t.Errorf("%s series = %v, %v; want %v", c.scope, got, err, want)
		}
	}
	if total, err := s.BytesTotal(ctx); err != nil || total != 700 {
		t.Errorf("bytes total = %d, %v; want 700", total, err)
	}
}

// Finished days roll up into daily buckets, which a daily series and the
// top users read together with today's hourly buckets. Pruning then drops
// hourly buckets past their retention but never a day not yet rolled up.
func TestRollupAndPruneUsage(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "u", nil)
	n := mustJoin(t, s)
	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	for i, at := range []time.Time{today.Add(-40 * day), today.Add(-1 * day), today.Add(3 * time.Hour)} {
		req := panelsync.PollRequest{Seq: int64(i + 1), Usage: map[string]int64{u.ID: 1000}}
		if _, err := s.RecordPoll(ctx, n.ID, req, "", at); err != nil {
			t.Fatal(err)
		}
	}
	now := today.Add(4 * time.Hour)
	if n, err := s.PruneUsage(ctx, now); err != nil || n != 0 {
		t.Fatalf("prune before rollup removed %d, %v; want 0", n, err)
	}
	if wm, err := s.RollupUsage(ctx, now); err != nil || wm != today.Unix() {
		t.Fatalf("rollup = %d, %v; want %d", wm, err, today.Unix())
	}
	series, err := s.UsageSeries(ctx, UsageUser, u.ID, today.Add(-2*day), now, day)
	if err != nil || len(series) != 3 || series[1].Bytes != 1000 || series[2].Bytes != 1000 {
		t.Fatalf("daily series = %v, %v", series, err)
	}
	if n, err := s.PruneUsage(ctx, now); err != nil || n != 3 {
		t.Fatalf("prune removed %d, %v; want the user's, the workspace's and the node's 40-day-old hour", n, err)
	}
	top, err := s.TopUsers(ctx, AllWorkspaces(), today.Add(-90*day), day, 5)
	if err != nil || len(top) != 1 || top[0].Bytes != 3000 || top[0].Name != "u" {
		t.Errorf("top users = %v, %v; want u with 3000 from daily and hourly", top, err)
	}
}

// Rate samples keep one row per minute and go after RateRetention.
func TestRateSamplesExpire(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Date(2026, 12, 16, 10, 0, 30, 0, time.UTC)
	for _, at := range []time.Time{now.Add(-50 * time.Hour), now.Add(-time.Minute), now.Add(-10 * time.Second), now} {
		if err := s.RecordRates(ctx, at, 8, map[string]float64{"n1": 8}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PruneUsage(ctx, now); err != nil {
		t.Fatal(err)
	}
	got, err := s.RateSeries(ctx, "", now.Add(-RateRetention))
	if err != nil || len(got) != 2 {
		t.Errorf("fleet rate series = %v, %v; want two minutes", got, err)
	}
}
