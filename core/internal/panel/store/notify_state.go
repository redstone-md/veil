package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// NotifySettings are the thresholds of the conditions the panel announces
// on its own: how many days before expiry a user is warned, at what share
// of the quota, and after how many minutes without a poll a node is
// offline.
type NotifySettings struct {
	ExpiryDays     int
	QuotaPercent   int
	OfflineMinutes int
}

// Notification setting bounds and defaults.
const (
	DefaultExpiryDays     = 3
	MaxExpiryDays         = 60
	DefaultQuotaPercent   = 80
	MinQuotaPercent       = 50
	MaxQuotaPercent       = 99
	DefaultOfflineMinutes = 5
	MaxOfflineMinutes     = 1440
)

// ErrBadNotifySetting is a notification setting outside its bounds.
var ErrBadNotifySetting = errors.New("panel store: notification setting out of range")

// GetNotifySettings returns the notification thresholds.
func (s *Store) GetNotifySettings(ctx context.Context) (NotifySettings, error) {
	var (
		n   NotifySettings
		err error
	)
	if n.ExpiryDays, err = intSetting(ctx, s.db, "notify_expiry_days", DefaultExpiryDays); err != nil {
		return n, err
	}
	if n.QuotaPercent, err = intSetting(ctx, s.db, "notify_quota_percent", DefaultQuotaPercent); err != nil {
		return n, err
	}
	n.OfflineMinutes, err = intSetting(ctx, s.db, "notify_offline_minutes", DefaultOfflineMinutes)
	return n, err
}

// SetNotifySettings replaces the notification thresholds. A zero field keeps
// its current value; one out of bounds is ErrBadNotifySetting.
func (s *Store) SetNotifySettings(ctx context.Context, n NotifySettings) error {
	if !inRange(n.ExpiryDays, 1, MaxExpiryDays) || !inRange(n.QuotaPercent, MinQuotaPercent, MaxQuotaPercent) ||
		!inRange(n.OfflineMinutes, 1, MaxOfflineMinutes) {
		return ErrBadNotifySetting
	}
	old, err := s.GetNotifySettings(ctx)
	if err != nil {
		return err
	}
	keepIfZero(&n.ExpiryDays, old.ExpiryDays)
	keepIfZero(&n.QuotaPercent, old.QuotaPercent)
	keepIfZero(&n.OfflineMinutes, old.OfflineMinutes)
	_, err = s.db.ExecContext(ctx, `
INSERT INTO settings(key, value) VALUES ('notify_expiry_days', ?), ('notify_quota_percent', ?), ('notify_offline_minutes', ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		strconv.Itoa(n.ExpiryDays), strconv.Itoa(n.QuotaPercent), strconv.Itoa(n.OfflineMinutes))
	if err != nil {
		return fmt.Errorf("panel store: set notification settings: %w", err)
	}
	return nil
}

// NotifyWatermark returns the ID of the last audit entry turned into
// events.
func (s *Store) NotifyWatermark(ctx context.Context) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM meta WHERE key = 'notify_audit_id'), 0)`).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("panel store: read notify watermark: %w", err)
	}
	return id, nil
}

// AuditAfter returns up to limit audit entries with an ID above after,
// oldest first, with no entry of a lower ID still to appear: SQLite writes
// one transaction at a time, and on PostgreSQL the read waits behind the
// audit fence (see auditFenceKey).
func (s *Store) AuditAfter(ctx context.Context, after int64, limit int) ([]AuditEntry, error) {
	if !s.Postgres() {
		return auditAfter(ctx, s.db, after, limit)
	}
	// READ COMMITTED takes the read's snapshot when the SELECT starts, after
	// the fence is passed; a stricter level would take it at the first
	// statement, the fence itself.
	raw, err := s.db.raw.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("panel store: audit after: %w", err)
	}
	defer func() { _ = raw.Rollback() }()
	tx := &sqlTx{raw: raw, d: s.db.d}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(?)`, int64(auditFenceKey)); err != nil {
		return nil, fmt.Errorf("panel store: audit fence: %w", err)
	}
	return auditAfter(ctx, tx, after, limit)
}

func auditAfter(ctx context.Context, q execer, after int64, limit int) ([]AuditEntry, error) {
	rows, err := q.QueryContext(ctx, `
SELECT `+auditCols+` FROM audit_log WHERE id > ? ORDER BY id LIMIT ?`, after, limit)
	if err != nil {
		return nil, fmt.Errorf("panel store: audit after: %w", err)
	}
	defer rows.Close()
	return scanAuditRows(rows)
}

// CountAudit counts the entries of action from ip between since and until.
func (s *Store) CountAudit(ctx context.Context, action, ip string, since, until time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = ? AND ip = ? AND at >= ? AND at <= ?`,
		action, ip, since.Unix(), until.Unix()).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("panel store: count audit: %w", err)
	}
	return n, nil
}

// MarkedSubjects returns the subjects that have a mark of kind.
func (s *Store) MarkedSubjects(ctx context.Context, kind string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT subject FROM notify_marks WHERE kind = ?`, kind)
	if err != nil {
		return nil, fmt.Errorf("panel store: list marks: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var subject string
		if err := rows.Scan(&subject); err != nil {
			return nil, fmt.Errorf("panel store: scan mark: %w", err)
		}
		out[subject] = true
	}
	return out, rows.Err()
}

// PruneNotify drops events past EventRetention that have nothing left to
// deliver, the marks of users and nodes that are gone, and marks of other
// subjects (such as a sign-in address) older than a day. It returns how
// many rows it removed.
func (s *Store) PruneNotify(ctx context.Context, now time.Time) (int64, error) {
	var removed int64
	err := s.inTx(ctx, func(tx *sqlTx) error {
		removed = 0
		for _, del := range []struct {
			sql  string
			args []any
		}{
			{`DELETE FROM notify_events WHERE created_at < ? AND NOT EXISTS (
    SELECT 1 FROM notify_deliveries d WHERE d.event_id = notify_events.id AND d.next_at IS NOT NULL)`,
				[]any{now.Add(-EventRetention).Unix()}},
			{`DELETE FROM notify_marks WHERE kind LIKE 'user.%' AND subject NOT IN (SELECT id FROM users)`, nil},
			{`DELETE FROM notify_marks WHERE kind LIKE 'node.%' AND subject NOT IN (SELECT id FROM nodes)`, nil},
			{`DELETE FROM notify_marks WHERE kind NOT LIKE 'user.%' AND kind NOT LIKE 'node.%' AND at < ?`,
				[]any{now.Add(-day).Unix()}},
		} {
			res, err := tx.ExecContext(ctx, del.sql, del.args...)
			if err != nil {
				return fmt.Errorf("panel store: prune notifications: %w", err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("panel store: prune notifications: %w", err)
			}
			removed += n
		}
		return nil
	})
	return removed, err
}
