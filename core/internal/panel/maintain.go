package panel

import (
	"context"
	"sync"
	"time"
)

// maintenanceInterval is how often RunMaintenance re-checks expiry and quotas.
const maintenanceInterval = time.Minute

// Maintain applies the monthly usage reset, expiry and quota rules at now
// (see store.Store.Maintain) and logs how many users changed, and a clock
// that stepped back into an earlier month. It then rolls finished days of
// usage history into daily buckets and drops audit entries, usage history
// and finished notifications past their retention.
func (p *Panel) Maintain(ctx context.Context, now time.Time) error {
	m, err := p.Store.Maintain(ctx, now)
	if err != nil {
		return err
	}
	if m.RewoundFrom != 0 {
		p.logger().Warn("the clock is in an earlier month than the panel last recorded; usage was not reset, check the system clock",
			"recorded_month", m.RewoundFrom, "now", now.UTC().Format("2006-01"))
	}
	if len(m.Changed) > 0 {
		p.logger().Info("panel maintenance updated users", "count", len(m.Changed))
	}
	pruned, err := p.Store.PruneAudit(ctx, now)
	if err != nil {
		return err
	}
	if pruned > 0 {
		p.logger().Info("panel maintenance pruned the audit log", "entries", pruned)
	}
	if _, err := p.Store.RollupUsage(ctx, now); err != nil {
		return err
	}
	if _, err := p.Store.PruneNotify(ctx, now); err != nil {
		return err
	}
	if err := p.Store.PruneCommands(ctx, now); err != nil {
		return err
	}
	_, err = p.Store.PruneUsage(ctx, now)
	return err
}

// runLeader runs the work only one replica may do, until ctx is done: the
// maintenance, the notification dispatcher with its condition checks,
// scheduled backups, and the per-minute rate samples (see RunSampler).
func (p *Panel) runLeader(ctx context.Context) {
	p.leading.Store(true)
	defer p.leading.Store(false)
	var wg sync.WaitGroup
	wg.Go(func() { p.RunMaintenance(ctx) })
	wg.Go(func() { p.notifications().Run(ctx) })
	wg.Go(func() { p.backups().Run(ctx) })
	wg.Wait()
}

// RunMaintenance runs Maintain immediately and then every minute until ctx is
// done. Failures are logged and retried on the next tick.
func (p *Panel) RunMaintenance(ctx context.Context) {
	ticker := time.NewTicker(maintenanceInterval)
	defer ticker.Stop()
	for {
		if err := p.Maintain(ctx, p.now()); err != nil && ctx.Err() == nil {
			p.logger().Error("panel maintenance failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
