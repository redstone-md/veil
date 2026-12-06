package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/redstone-md/veil/core/internal/users"
)

// periodOf returns t's UTC month as YYYYMM, the form stored in meta.
func periodOf(t time.Time) int64 {
	t = t.UTC()
	return int64(t.Year())*100 + int64(t.Month())
}

// Maintain brings stored users in line with the clock, in one transaction.
//
// When now falls in a different UTC month than the stored period, every
// user's Used and every node's UsedMonth are zeroed and quota_exceeded users
// become active; a period of 0 (never recorded) is only stamped, nothing is
// reset. Then active users whose ExpiresAt has passed become expired, expired
// users whose ExpiresAt is nil or in the future become active again, and
// active users at or over their quota become quota_exceeded. Past node_usage
// rows are kept as history.
//
// Each user whose status or Used changed gets a new revision, so nodes learn
// the new state on their next poll; changed lists those users. A second call
// in the same instant changes nothing.
func (s *Store) Maintain(ctx context.Context, now time.Time) (changed []string, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		var stored int64
		if err := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'period'`).Scan(&stored); err != nil {
			return fmt.Errorf("panel store: read period: %w", err)
		}
		period := periodOf(now)
		rollover := stored != 0 && stored != period
		if stored != period {
			if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = 'period'`, period); err != nil {
				return fmt.Errorf("panel store: store period: %w", err)
			}
		}
		if rollover {
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET used_month = 0`); err != nil {
				return fmt.Errorf("panel store: reset node usage: %w", err)
			}
		}

		all, err := queryUsers(ctx, tx, selectUserSQL+` ORDER BY created_at, id`)
		if err != nil {
			return err
		}
		for _, u := range all {
			next := u
			if rollover {
				next.Used = 0
				if next.Status == users.StatusQuotaExceeded {
					next.Status = users.StatusActive
				}
			}
			next.Status = settleStatus(next, now)
			if next.Status == u.Status && next.Used == u.Used {
				continue
			}
			rev, err := nextRevision(ctx, tx)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE users SET status = ?, used = ?, revision = ? WHERE id = ?`,
				string(next.Status), next.Used, rev, u.ID); err != nil {
				return fmt.Errorf("panel store: maintain user: %w", err)
			}
			changed = append(changed, u.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return changed, nil
}

// settleStatus applies the expiry and quota rules to u at now. Revoked and
// quota_exceeded users keep their status; the monthly reset is what frees
// the latter.
func settleStatus(u User, now time.Time) users.Status {
	status := u.Status
	expired := u.ExpiresAt != nil && !u.ExpiresAt.After(now)
	switch {
	case status == users.StatusActive && expired:
		status = users.StatusExpired
	case status == users.StatusExpired && !expired:
		status = users.StatusActive
	}
	if status == users.StatusActive && u.Quota != nil && u.Used >= *u.Quota {
		status = users.StatusQuotaExceeded
	}
	return status
}
