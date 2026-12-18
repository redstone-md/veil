package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

// RecordPoll stores a node's check-in. Usage is applied once per seq: a
// request whose Seq is not greater than the node's LastSeq changes no usage,
// so a retried batch is not counted twice. Applied usage is added to each
// existing user's Used (times the node's multiplier), to the node's
// per-month usage, UsedMonth and cap counter (raw), and sets
// RateBps from the bytes over the time since the previous poll. All sums
// saturate at math.MaxInt64. A poll that carries no usage resets RateBps to
// 0; a replayed batch leaves it alone. Info, LastPoll and RemoteAddr are
// always updated. A negative usage value fails the whole call with
// ErrBadUsage and writes nothing.
//
// In the same transaction, every user in the batch who is active, has a
// quota and has used at least that much is set to quota_exceeded at a new
// revision and listed in exceeded. Because the flip is atomic with the usage,
// a lost response cannot leave such a user active. A poll that arrives in a
// new UTC month first runs the monthly reset (see Maintain), and users whose
// own period has ended start the next one, so the bytes count in the new
// period. A user on hold who appears in the poll, with usage or a device, has
// connected for the first time: their expiry starts (see activateOnHold)
// before the usage is applied.
func (s *Store) RecordPoll(ctx context.Context, nodeID string, req panelsync.PollRequest, remote string, now time.Time) (exceeded []string, err error) {
	for _, n := range req.Usage {
		if n < 0 {
			return nil, ErrBadUsage
		}
	}
	info, err := json.Marshal(req.Info)
	if err != nil {
		return nil, fmt.Errorf("panel store: encode node info: %w", err)
	}
	err = s.inTx(ctx, func(tx *sqlTx) error {
		exceeded = nil
		if err := rollIfNewMonth(ctx, tx, now); err != nil {
			return err
		}
		if _, err := rollDuePeriods(ctx, tx, now); err != nil {
			return err
		}
		if _, err := activateOnHold(ctx, tx, seenUsers(req), now); err != nil {
			return err
		}
		var (
			lastSeq  int64
			lastPoll sql.NullInt64
			rate     float64
			usedMo   int64
			cp       nodeCap
		)
		err := tx.QueryRowContext(ctx, `
SELECT last_seq, last_poll, rate_bps, used_month, traffic_reset_day, cap_used, cap_period, consumption_multiplier
FROM nodes WHERE id = ?`, nodeID).
			Scan(&lastSeq, &lastPoll, &rate, &usedMo, &cp.resetDay, &cp.used, &cp.period, &cp.multiplier)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("panel store: lookup node: %w", err)
		}

		var total int64
		switch {
		case req.Seq > lastSeq && len(req.Usage) > 0:
			if total, exceeded, err = applyUsage(ctx, tx, nodeID, req.Usage, cp.multiplier, now); err != nil {
				return err
			}
			rate = 0
			if lastPoll.Valid {
				if secs := float64(now.Unix() - lastPoll.Int64); secs > 0 {
					rate = float64(total) / secs
				}
			}
			lastSeq = req.Seq
		case req.Seq == 0:
			rate = 0
		}
		if err := cp.advance(ctx, tx, nodeID, total, now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
UPDATE nodes SET last_seq = ?, used_month = ?, rate_bps = ?,
    info = ?, last_poll = ?, remote_addr = ?, cap_used = ?, cap_period = ? WHERE id = ?`,
			lastSeq, satAdd(usedMo, total), rate, string(info), now.Unix(), remote, cp.used, cp.period, nodeID)
		if err != nil {
			return fmt.Errorf("panel store: update node: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return exceeded, nil
}

// applyUsage adds one batch to the users, node_usage and usage history
// tables and marks users at or over quota as exceeded. A user's Used, and
// the user and workspace history, take the bytes times the node's
// multiplier; node_usage and the node's own figures take them raw. It
// returns the raw bytes applied and the users now over quota.
func applyUsage(ctx context.Context, tx *sqlTx, nodeID string, usage map[string]int64, mult float64, now time.Time) (total int64, exceeded []string, err error) {
	month := now.UTC().Format("2006-01")
	for _, userID := range slices.Sorted(maps.Keys(usage)) {
		n := usage[userID]
		if n <= 0 {
			continue
		}
		var (
			used         int64
			quota        sql.NullInt64
			status, name string
			workspace    string
		)
		err := tx.QueryRowContext(ctx, `SELECT used, quota, status, name, workspace_id FROM users WHERE id = ?`, userID).
			Scan(&used, &quota, &status, &name, &workspace)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, nil, fmt.Errorf("panel store: lookup usage user: %w", err)
		}
		counted := charged(n, mult)
		used = satAdd(used, counted)
		if _, err := tx.ExecContext(ctx, `UPDATE users SET used = ?, last_seen = ? WHERE id = ?`,
			used, now.Unix(), userID); err != nil {
			return 0, nil, fmt.Errorf("panel store: add user usage: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO node_usage(node_id, user_id, month, bytes) VALUES (?, ?, ?, ?)
ON CONFLICT(node_id, user_id, month) DO UPDATE SET bytes = `+satAddSQL("node_usage.bytes", "excluded.bytes"),
			nodeID, userID, month, n, int64(math.MaxInt64), int64(math.MaxInt64)); err != nil {
			return 0, nil, fmt.Errorf("panel store: add node usage: %w", err)
		}
		if err := addHourly(ctx, tx, scopeUser, userID, now, counted); err != nil {
			return 0, nil, err
		}
		if err := addHourly(ctx, tx, scopeWorkspace, workspace, now, counted); err != nil {
			return 0, nil, err
		}
		total = satAdd(total, n)
		if users.Status(status) == users.StatusActive && quota.Valid && used >= quota.Int64 {
			rev, err := nextRevision(ctx, tx)
			if err != nil {
				return 0, nil, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE users SET status = ?, revision = ? WHERE id = ?`,
				string(users.StatusQuotaExceeded), rev, userID); err != nil {
				return 0, nil, fmt.Errorf("panel store: mark quota exceeded: %w", err)
			}
			if err := systemAudit(ctx, tx, now, "user.status_change", User{ID: userID, Name: name, Workspace: workspace},
				statusChange(users.StatusActive, users.StatusQuotaExceeded)); err != nil {
				return 0, nil, err
			}
			exceeded = append(exceeded, userID)
		}
	}
	if err := addNodeTotals(ctx, tx, nodeID, now, total); err != nil {
		return 0, nil, err
	}
	return total, exceeded, nil
}

// satAddSQL is satAdd in SQL for two column expressions, taking
// math.MaxInt64 twice as arguments. Portable: SQLite has no LEAST and
// PostgreSQL no two-argument MIN.
func satAddSQL(a, b string) string {
	return `CASE WHEN ` + a + ` > ? - ` + b + ` THEN ? ELSE ` + a + ` + ` + b + ` END`
}

// satAdd adds two non-negative counters, capping at math.MaxInt64.
func satAdd(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// seenUsers lists the users a poll shows connecting: those with usage and
// those with a device seen, sorted and without duplicates.
func seenUsers(req panelsync.PollRequest) []string {
	var ids []string
	for id, n := range req.Usage {
		if n > 0 {
			ids = append(ids, id)
		}
	}
	for _, d := range req.Devices {
		ids = append(ids, d.UserID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}
