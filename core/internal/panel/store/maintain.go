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

// Maintenance is what one Maintain pass did.
type Maintenance struct {
	// Changed lists the users given a new revision.
	Changed []string
	// RewoundFrom is the stored period (YYYYMM) when now fell in an earlier
	// month, which means the clock stepped back; otherwise 0.
	RewoundFrom int64
}

// Maintain brings stored users in line with the clock, in one transaction.
//
// When now falls in a later UTC month than the stored period, the Used of
// every user on the month strategy and every node's UsedMonth are zeroed; a period of 0 (never recorded)
// is only stamped, nothing is reset. An earlier month means the clock stepped
// back: the period is re-stamped without a reset, since that month's reset
// has already happened, and RewoundFrom reports it. The cost is that a step
// back across midnight on the 1st resets usage a second time when the clock
// passes midnight again; keeping the later period instead would skip the real
// next reset after a clock that ran a month ahead.
//
// Users on a per-user strategy whose period has ended start the next one
// with Used zeroed (see rollDuePeriods).
//
// Then every user who is not revoked is settled (see SettleStatus). Past
// node_usage rows are kept as history.
//
// Each user whose status or Used changed gets a new revision, so nodes learn
// the new state on their next poll. A second call in the same instant changes
// nothing.
func (s *Store) Maintain(ctx context.Context, now time.Time) (Maintenance, error) {
	var m Maintenance
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		m, err = maintainTx(ctx, tx, now)
		return err
	})
	return m, err
}

func storedPeriod(ctx context.Context, tx *sql.Tx) (int64, error) {
	var stored int64
	if err := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'period'`).Scan(&stored); err != nil {
		return 0, fmt.Errorf("panel store: read period: %w", err)
	}
	return stored, nil
}

// rollIfNewMonth runs the maintenance pass when now has entered a later month
// than the stored period. RecordPoll calls it first, so usage reported after
// midnight UTC counts in the new month instead of being added to the old
// month's total and zeroed with it at the next tick.
func rollIfNewMonth(ctx context.Context, tx *sql.Tx, now time.Time) error {
	stored, err := storedPeriod(ctx, tx)
	if err != nil || stored == 0 || periodOf(now) <= stored {
		return err
	}
	_, err = maintainTx(ctx, tx, now)
	return err
}

func maintainTx(ctx context.Context, tx *sql.Tx, now time.Time) (Maintenance, error) {
	var m Maintenance
	stored, err := storedPeriod(ctx, tx)
	if err != nil {
		return m, err
	}
	period := periodOf(now)
	rollover := stored != 0 && period > stored
	if period < stored {
		m.RewoundFrom = stored
	}
	if stored != period {
		if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = 'period'`, period); err != nil {
			return m, fmt.Errorf("panel store: store period: %w", err)
		}
	}
	if rollover {
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET used_month = 0`); err != nil {
			return m, fmt.Errorf("panel store: reset node usage: %w", err)
		}
		if err := addAudit(ctx, tx, AuditEntry{At: now, Actor: SystemActor, Action: "users.month_reset",
			Detail: []byte(fmt.Sprintf(`{"from":%d,"to":%d}`, stored, period))}); err != nil {
			return m, err
		}
	}

	if m.Changed, err = rollDuePeriods(ctx, tx, now); err != nil {
		return m, err
	}

	all, err := queryUsers(ctx, tx, selectUserSQL+` ORDER BY created_at, id`)
	if err != nil {
		return m, err
	}
	for _, u := range all {
		next := u
		if rollover && u.ResetStrategy == ResetMonth {
			next.Used = 0
		}
		next.Status = SettleStatus(next, now)
		if next.Status == u.Status && next.Used == u.Used {
			continue
		}
		rev, err := nextRevision(ctx, tx)
		if err != nil {
			return m, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET status = ?, used = ?, revision = ? WHERE id = ?`,
			string(next.Status), next.Used, rev, u.ID); err != nil {
			return m, fmt.Errorf("panel store: maintain user: %w", err)
		}
		if next.Status != u.Status {
			if err := systemAudit(ctx, tx, now, "user.status_change", u, statusChange(u.Status, next.Status)); err != nil {
				return m, err
			}
		}
		m.Changed = append(m.Changed, u.ID)
	}
	return m, nil
}

// SettleStatus derives u's status at now. Revoked is the operator's choice
// and stays. Every other status is recomputed: on hold while OnHoldDays is
// set, else expired once ExpiresAt has passed, else quota_exceeded at or over
// Quota, else active. The rule works both ways, so an extended expiry, a
// raised or cleared quota and a usage reset each let a user back in as
// promptly as they were shut out.
func SettleStatus(u User, now time.Time) users.Status {
	switch {
	case u.Status == users.StatusRevoked:
		return users.StatusRevoked
	case u.OnHoldDays != nil:
		return StatusOnHold
	case u.ExpiresAt != nil && !u.ExpiresAt.After(now):
		return users.StatusExpired
	case u.Quota != nil && u.Used >= *u.Quota:
		return users.StatusQuotaExceeded
	default:
		return users.StatusActive
	}
}
