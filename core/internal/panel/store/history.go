package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"
)

// Usage history scopes as stored in usage_hourly and usage_daily.
// A workspace's bytes are written with each user's, so they outlive the
// users it removes and deleting users cannot reset its monthly quota.
const (
	scopeUser      = "u"
	scopeNode      = "n"
	scopeWorkspace = "w"
)

// Usage history retention bounds, in days. Hourly buckets must cover the
// 7-day range the API answers from them.
const (
	DefaultUsageHourlyDays = 30
	DefaultUsageDailyDays  = 400
	MinUsageHourlyDays     = 7
	MaxUsageHourlyDays     = 90
	MinUsageDailyDays      = 30
	MaxUsageDailyDays      = 3650
)

// RateRetention is how long per-minute throughput samples are kept.
const RateRetention = 48 * time.Hour

const day = 24 * time.Hour

// hourStart and dayStart truncate t to its UTC hour or day, in unix seconds.
func hourStart(t time.Time) int64 { return t.Unix() - t.Unix()%3600 }
func dayStart(t time.Time) int64  { return t.Unix() - t.Unix()%86400 }

// addHourly adds n bytes to the hourly bucket of (scope, id) that holds now.
func addHourly(ctx context.Context, tx *sqlTx, scope, id string, now time.Time, n int64) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO usage_hourly(scope, id, hour, bytes) VALUES (?, ?, ?, ?)
ON CONFLICT(scope, id, hour) DO UPDATE SET bytes = `+satAddSQL("usage_hourly.bytes", "excluded.bytes"),
		scope, id, hourStart(now), n, int64(math.MaxInt64), int64(math.MaxInt64))
	if err != nil {
		return fmt.Errorf("panel store: add hourly usage: %w", err)
	}
	return nil
}

// addNodeTotals adds a poll batch's bytes to the node's hourly bucket and to
// the panel's all-time counter.
func addNodeTotals(ctx context.Context, tx *sqlTx, nodeID string, now time.Time, total int64) error {
	if total <= 0 {
		return nil
	}
	if err := addHourly(ctx, tx, scopeNode, nodeID, now, total); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE meta SET value = CASE WHEN value > ? THEN ? ELSE value + ? END
WHERE key = 'bytes_total'`, int64(math.MaxInt64)-total, int64(math.MaxInt64), total)
	if err != nil {
		return fmt.Errorf("panel store: add bytes total: %w", err)
	}
	return nil
}

// RecordRates stores one throughput sample for the minute that holds at:
// the fleet's under node ID "" and each node's under its ID. A second call
// in the same minute replaces the first.
func (s *Store) RecordRates(ctx context.Context, at time.Time, fleet float64, nodes map[string]float64) error {
	minute := at.Unix() - at.Unix()%60
	return s.inTx(ctx, func(tx *sqlTx) error {
		put := func(id string, bps float64) error {
			_, err := tx.ExecContext(ctx, `
INSERT INTO rate_samples(node_id, at, bps) VALUES (?, ?, ?)
ON CONFLICT(node_id, at) DO UPDATE SET bps = excluded.bps`, id, minute, bps)
			if err != nil {
				return fmt.Errorf("panel store: record rate: %w", err)
			}
			return nil
		}
		if err := put("", fleet); err != nil {
			return err
		}
		for id, bps := range nodes {
			if err := put(id, bps); err != nil {
				return err
			}
		}
		return nil
	})
}

// RollupUsage sums every finished UTC day of hourly usage into usage_daily
// and returns the start of the first day still read from hourly buckets.
// Each day is summed once, when it has ended; polls only ever write the
// current hour, so a summed day does not change.
func (s *Store) RollupUsage(ctx context.Context, now time.Time) (int64, error) {
	var wm int64
	err := s.inTx(ctx, func(tx *sqlTx) error {
		var err error
		wm, err = rolledDay(ctx, tx)
		if err != nil {
			return err
		}
		today := dayStart(now)
		if wm == 0 {
			// First pass: start at the oldest hourly bucket, or today.
			var oldest sql.NullInt64
			if err := tx.QueryRowContext(ctx, `SELECT MIN(hour) FROM usage_hourly`).Scan(&oldest); err != nil {
				return fmt.Errorf("panel store: oldest usage hour: %w", err)
			}
			wm = today
			if oldest.Valid && oldest.Int64 < today {
				wm = oldest.Int64 - oldest.Int64%86400
			}
		}
		for ; wm < today; wm += 86400 {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO usage_daily(scope, id, day, bytes)
SELECT scope, id, ?, SUM(bytes) FROM usage_hourly WHERE hour >= ? AND hour < ? GROUP BY scope, id
ON CONFLICT(scope, id, day) DO UPDATE SET bytes = excluded.bytes`, wm, wm, wm+86400); err != nil {
				return fmt.Errorf("panel store: roll up usage: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = 'usage_rolled_day'`, wm); err != nil {
			return fmt.Errorf("panel store: store rolled day: %w", err)
		}
		return nil
	})
	return wm, err
}

func rolledDay(ctx context.Context, q execer) (int64, error) {
	var wm int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM meta WHERE key = 'usage_rolled_day'), 0)`).Scan(&wm)
	if err != nil {
		return 0, fmt.Errorf("panel store: read rolled day: %w", err)
	}
	return wm, nil
}

// PruneUsage deletes hourly and daily buckets past their retention settings
// and throughput samples past RateRetention, and returns how many rows it
// removed. Hourly buckets of a day not yet rolled up stay.
func (s *Store) PruneUsage(ctx context.Context, now time.Time) (int64, error) {
	var removed int64
	err := s.inTx(ctx, func(tx *sqlTx) error {
		removed = 0
		hourly, err := intSetting(ctx, tx, "usage_hourly_retention_days", DefaultUsageHourlyDays)
		if err != nil {
			return err
		}
		daily, err := intSetting(ctx, tx, "usage_daily_retention_days", DefaultUsageDailyDays)
		if err != nil {
			return err
		}
		wm, err := rolledDay(ctx, tx)
		if err != nil {
			return err
		}
		hourCut := min(now.Add(-time.Duration(hourly)*day).Unix(), wm)
		for _, del := range []struct {
			sql string
			arg int64
		}{
			{`DELETE FROM usage_hourly WHERE hour < ?`, hourCut},
			{`DELETE FROM usage_daily WHERE day < ?`, now.Add(-time.Duration(daily) * day).Unix()},
			{`DELETE FROM rate_samples WHERE at < ?`, now.Add(-RateRetention).Unix()},
		} {
			res, err := tx.ExecContext(ctx, del.sql, del.arg)
			if err != nil {
				return fmt.Errorf("panel store: prune usage: %w", err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("panel store: prune usage: %w", err)
			}
			removed += n
		}
		return nil
	})
	return removed, err
}

// intSetting reads an integer setting, or def when it is not set.
func intSetting(ctx context.Context, q execer, key string, def int) (int, error) {
	var v int
	err := q.QueryRowContext(ctx,
		`SELECT COALESCE(CAST((SELECT value FROM settings WHERE key = ?) AS INTEGER), ?)`, key, def).Scan(&v)
	if err != nil {
		return 0, fmt.Errorf("panel store: read %s: %w", key, err)
	}
	return v, nil
}
