package store

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
)

// PostgreSQL numbers an audit entry when it is inserted but shows it when
// its transaction commits, so a later entry can appear first. The reader
// behind the notification watermark must not move past the earlier one:
// every entry is read once both have committed.
func TestAuditAfterWaitsForEntriesInFlight(t *testing.T) {
	if !pgtest.Enabled() {
		t.Skip("PostgreSQL only: SQLite writes one transaction at a time")
	}
	ctx := context.Background()
	s := openStore(t)
	now := time.Now()
	inserted, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	first := make(chan error, 1)
	go func() {
		first <- s.inTx(ctx, func(tx *sqlTx) error {
			if err := addAudit(ctx, tx, AuditEntry{At: now, Action: "first"}); err != nil {
				return err
			}
			once.Do(func() { close(inserted) })
			<-release
			return nil
		})
	}()
	<-inserted
	if err := s.AddAudit(ctx, AuditEntry{At: now, Action: "second"}); err != nil {
		t.Fatal(err)
	}

	var watermark int64
	seen := map[string]bool{}
	scan := func() {
		entries, err := s.AuditAfter(ctx, watermark, 10)
		if err != nil {
			t.Error(err)
			return
		}
		for _, e := range entries {
			seen[e.Action] = true
			watermark = e.ID
		}
	}
	scanned := make(chan struct{})
	go func() {
		defer close(scanned)
		scan()
	}()
	time.Sleep(100 * time.Millisecond) // the scan runs while "first" is uncommitted
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	<-scanned
	scan()
	if !seen["first"] || !seen["second"] {
		t.Errorf("read %v; want both entries", seen)
	}
}

// The audit fence is a panel's own: an entry in flight in one schema does
// not hold up the audit reader of a panel in another schema of the same
// database.
func TestAuditFenceIsPerSchema(t *testing.T) {
	if !pgtest.Enabled() {
		t.Skip("PostgreSQL only: SQLite has no fence")
	}
	ctx := context.Background()
	writer, reader := openStore(t), openStore(t)
	inserted, release := make(chan struct{}), make(chan struct{})
	written := make(chan error, 1)
	go func() {
		written <- writer.inTx(ctx, func(tx *sqlTx) error {
			if err := addAudit(ctx, tx, AuditEntry{At: time.Now(), Action: "pending"}); err != nil {
				return err
			}
			close(inserted)
			<-release
			return nil
		})
	}()
	<-inserted
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := reader.AuditAfter(rctx, 0, 10)
	close(release)
	if err != nil {
		t.Errorf("the other schema's reader: %v", err)
	}
	if err := <-written; err != nil {
		t.Fatal(err)
	}
}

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
