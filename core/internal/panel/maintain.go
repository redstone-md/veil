package panel

import (
	"context"
	"time"
)

// maintenanceInterval is how often RunMaintenance re-checks expiry and quotas.
const maintenanceInterval = time.Minute

// Maintain applies the monthly usage reset, expiry and quota rules at now
// (see store.Store.Maintain) and logs how many users changed.
func (p *Panel) Maintain(ctx context.Context, now time.Time) error {
	changed, err := p.Store.Maintain(ctx, now)
	if err != nil {
		return err
	}
	if len(changed) > 0 {
		p.logger().Info("panel maintenance updated users", "count", len(changed))
	}
	return nil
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
