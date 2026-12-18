package store

import (
	"context"
	"testing"
	"time"
)

// Maintenance pruning drops entries past the retention setting and keeps
// the rest; a shorter retention takes effect on the next pass.
func TestPruneAuditFollowsRetention(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	for _, age := range []int{400, 30, 1} {
		at := now.Add(-time.Duration(age) * 24 * time.Hour)
		if err := s.AddAudit(ctx, AuditEntry{At: at, Actor: "root", Action: "user.create"}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.PruneAudit(ctx, now); err != nil || n != 1 {
		t.Fatalf("prune at 365 days: %d, %v; want 1", n, err)
	}
	d, err := s.GetDefaults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d.AuditRetentionDays = 7
	if err := s.SetDefaults(ctx, d); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PruneAudit(ctx, now); err != nil || n != 1 {
		t.Fatalf("prune at 7 days: %d, %v; want 1", n, err)
	}
	left, err := s.ListAudit(ctx, AuditFilter{Scope: AllWorkspaces()})
	if err != nil || len(left) != 1 || !left[0].At.Equal(now.Add(-24*time.Hour)) {
		t.Errorf("left = %+v, %v", left, err)
	}
	d.AuditRetentionDays = MaxAuditRetentionDays + 1
	if err := s.SetDefaults(ctx, d); err != ErrBadRetention {
		t.Errorf("retention past the maximum: %v", err)
	}
}

// A usage period the panel ends on its own is recorded with the system as
// the actor.
func TestPeriodResetIsAuditedAsSystem(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	start := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	u := strategyUser(t, s, "daily", ResetDay, start)
	if _, err := s.Maintain(ctx, start.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListAudit(ctx, AuditFilter{Scope: AllWorkspaces(), Target: u.ID, Action: "user.period_reset"})
	if err != nil || len(got) != 1 || got[0].Actor != SystemActor || got[0].TargetLabel != "daily" {
		t.Errorf("entries = %+v, %v", got, err)
	}
}
