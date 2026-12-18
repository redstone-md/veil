package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

func details(mod func(*NodeDetails)) NodeDetails {
	d := NodeDetails{TrafficResetDay: DefaultResetDay, Multiplier: 1}
	if mod != nil {
		mod(&d)
	}
	return d
}

// User bytes through a node with a multiplier count that many times toward
// the user's quota; the node's own counters keep the raw bytes.
func TestMultiplierChargesUsersNotTheNode(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	quota := int64(300)
	u := mustUser(t, s, "u", &quota)
	n := mustJoin(t, s)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	if _, err := s.SetNodeDetails(ctx, n.ID, details(func(d *NodeDetails) { d.Multiplier = 2.5 }), now); err != nil {
		t.Fatal(err)
	}
	exceeded, err := s.RecordPoll(ctx, n.ID, panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 120}}, "", now)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetUser(ctx, AllWorkspaces(), u.ID)
	if got.Used != 300 || got.Status != users.StatusQuotaExceeded || len(exceeded) != 1 {
		t.Errorf("user used %d status %s exceeded %v; want 300 counted against the quota", got.Used, got.Status, exceeded)
	}
	node, _ := s.GetNode(ctx, n.ID)
	if node.UsedMonth != 120 || node.CapUsedAt(now) != 120 {
		t.Errorf("node used_month %d cap %d; want the raw 120", node.UsedMonth, node.CapUsedAt(now))
	}
	var raw int64
	if err := s.db.QueryRowContext(ctx, `SELECT bytes FROM node_usage WHERE node_id = ?`, n.ID).Scan(&raw); err != nil || raw != 120 {
		t.Errorf("node_usage %d, %v; want 120", raw, err)
	}
}

// The cap counter covers the node's own period: it starts again on the
// reset day, and a changed reset day recounts the new period from history.
func TestCapPeriodFollowsTheResetDay(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "u", nil)
	n := mustJoin(t, s)
	capBytes := int64(1000)
	day := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	set := func(reset int, now time.Time) Node {
		t.Helper()
		node, err := s.SetNodeDetails(ctx, n.ID, details(func(d *NodeDetails) { d.TrafficCapBytes, d.TrafficResetDay = &capBytes, reset }), now)
		if err != nil {
			t.Fatal(err)
		}
		return node
	}
	poll := func(seq, bytes int64, now time.Time) Node {
		t.Helper()
		if _, err := s.RecordPoll(ctx, n.ID, panelsync.PollRequest{Seq: seq, Usage: map[string]int64{u.ID: bytes}}, "", now); err != nil {
			t.Fatal(err)
		}
		node, _ := s.GetNode(ctx, n.ID)
		return node
	}
	set(15, day)
	poll(1, 600, day)
	if node := poll(2, 400, day.Add(time.Hour)); !node.CapReached(day.Add(time.Hour)) {
		t.Fatalf("after 1000 bytes cap used %d, want reached", node.CapUsedAt(day.Add(time.Hour)))
	}
	next := day.Add(24 * time.Hour) // the 15th: a new period
	if node, _ := s.GetNode(ctx, n.ID); node.CapReached(next) || node.CapUsedAt(next) != 0 {
		t.Errorf("on the reset day the stale count reads %d", node.CapUsedAt(next))
	}
	if node := poll(3, 50, next); node.CapUsedAt(next) != 50 {
		t.Errorf("first poll of the new period counts %d, want 50", node.CapUsedAt(next))
	}
	if node := set(1, next); node.CapUsedAt(next) != 1050 {
		t.Errorf("a reset day of the 1st recounts %d from history, want 1050", node.CapUsedAt(next))
	}
}

// Invalid details are refused with their own error and change nothing;
// codes are stored upper case.
func TestNodeDetailsValidation(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	n := mustJoin(t, s)
	now := time.Now()
	bad := func(d *DetailError, mod func(*NodeDetails)) {
		t.Helper()
		if _, err := s.SetNodeDetails(ctx, n.ID, details(mod), now); !errors.Is(err, d) {
			t.Errorf("got %v, want %v", err, d)
		}
	}
	thirty, cost := 29, int64(500)
	bad(ErrBadCountry, func(d *NodeDetails) { d.Country = "EU" })
	bad(ErrBadCountry, func(d *NodeDetails) { d.Country = "UK" })
	bad(ErrBadCountry, func(d *NodeDetails) { d.Country = "DEU" })
	bad(ErrBadCurrency, func(d *NodeDetails) { d.Currency = "ABC" })
	bad(ErrBadMultiplier, func(d *NodeDetails) { d.Multiplier = 0.05 })
	bad(ErrBadMultiplier, func(d *NodeDetails) { d.Multiplier = 10.5 })
	bad(ErrBadDay, func(d *NodeDetails) { d.BillingDay = &thirty })
	bad(ErrBadCost, func(d *NodeDetails) { d.MonthlyCostCents = &cost })

	got, err := s.SetNodeDetails(ctx, n.ID, details(func(d *NodeDetails) {
		d.Country, d.Currency, d.MonthlyCostCents, d.Multiplier = "de", "eur", &cost, 0.5
	}), now)
	if err != nil || got.Details.Country != "DE" || got.Details.Currency != "EUR" || *got.Details.MonthlyCostCents != 500 {
		t.Errorf("valid details: %+v, %v", got.Details, err)
	}
	if _, err := s.SetNodeDetails(ctx, "missing", details(nil), now); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown node: %v", err)
	}
}
