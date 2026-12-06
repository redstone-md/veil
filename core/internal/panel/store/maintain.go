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
// user's Used and every node's UsedMonth are zeroed; a period of 0 (never
// recorded) is only stamped, nothing is reset. Then every user who is not
// revoked is settled (see settleStatus): expired past ExpiresAt, else
// quota_exceeded at or over the quota, else active. Past node_usage rows are
// kept as history.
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

// settleStatus derives u's status at now. Revoked is the operator's choice
// and stays. Every other status is recomputed: expired once ExpiresAt has
// passed, else quota_exceeded at or over Quota, else active. The rule works
// both ways, so an extended expiry, a raised or cleared quota and the
// monthly reset each let a user back in as promptly as they were shut out.
func settleStatus(u User, now time.Time) users.Status {
	switch {
	case u.Status == users.StatusRevoked:
		return users.StatusRevoked
	case u.ExpiresAt != nil && !u.ExpiresAt.After(now):
		return users.StatusExpired
	case u.Quota != nil && u.Used >= *u.Quota:
		return users.StatusQuotaExceeded
	default:
		return users.StatusActive
	}
}
