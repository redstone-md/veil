package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// rollDuePeriods starts the next usage period of every user whose per-user
// period (day, week or rolling_30) ended at or before now: Used goes to zero,
// the status is settled and the user gets a new revision, so nodes see the
// reset. It returns those users' IDs.
func rollDuePeriods(ctx context.Context, tx *sqlTx, now time.Time) ([]string, error) {
	due, err := scanUsers(ctx, tx, selectUserSQL+` WHERE period_end IS NOT NULL AND period_end <= ? ORDER BY created_at, id`, now.Unix())
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, u := range due {
		u.Used = 0
		u.PeriodStart, u.PeriodEnd = u.ResetStrategy.period(u.PeriodStart, now)
		u.Status = SettleStatus(u, now)
		rev, err := nextRevision(ctx, tx)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET used = 0, period_start = ?, period_end = ?, status = ?, revision = ? WHERE id = ?`,
			u.PeriodStart.Unix(), unixOrNull(u.PeriodEnd), string(u.Status), rev, u.ID); err != nil {
			return nil, fmt.Errorf("panel store: roll usage period: %w", err)
		}
		if err := systemAudit(ctx, tx, now, "user.period_reset", u, map[string]any{"reset_strategy": u.ResetStrategy}); err != nil {
			return nil, err
		}
		ids = append(ids, u.ID)
	}
	return ids, nil
}

// ResetUsage zeroes a user's Used and starts a new usage period at now, so a
// rolling_30 user's next reset is 30 days away. The status is settled, which
// lets a user shut out by the quota back in. Per-node monthly usage is history
// and stays. An unknown user, or one outside sc, is ErrNotFound.
func (s *Store) ResetUsage(ctx context.Context, sc Scope, id string, now time.Time) (User, error) {
	return s.UpdateUser(ctx, sc, id, now, func(u *User) error {
		u.Used = 0
		u.PeriodStart, u.PeriodEnd = u.ResetStrategy.period(now, now)
		return nil
	})
}

// activateOnHold starts the expiry clock of each listed user who is on hold:
// ExpiresAt becomes now plus their on-hold days, the hold is cleared and the
// status settled, at a new revision. Users not on hold, and unknown IDs, are
// left alone. It returns the users activated.
func activateOnHold(ctx context.Context, tx *sqlTx, ids []string, now time.Time) ([]string, error) {
	var activated []string
	for _, id := range ids {
		u, err := scanUser(tx.QueryRowContext(ctx, selectUserSQL+` WHERE id = ? AND on_hold_days IS NOT NULL`, id))
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		expires := time.Unix(now.Add(time.Duration(*u.OnHoldDays)*24*time.Hour).Unix(), 0)
		u.ExpiresAt, u.OnHoldDays = &expires, nil
		u.Status = SettleStatus(u, now)
		rev, err := nextRevision(ctx, tx)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET expires_at = ?, on_hold_days = NULL, status = ?, revision = ? WHERE id = ?`,
			expires.Unix(), string(u.Status), rev, id); err != nil {
			return nil, fmt.Errorf("panel store: activate on-hold user: %w", err)
		}
		if err := systemAudit(ctx, tx, now, "user.hold_ended", u, map[string]any{"expires_at": expires.Unix()}); err != nil {
			return nil, err
		}
		activated = append(activated, id)
	}
	return activated, nil
}
