package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
)

// Defaults are the panel-wide settings: the group a new user joins when
// none is given, the device limit of a user without an override, the
// traffic reset strategy a new user gets when none is given, and how many
// days the audit log keeps an entry.
type Defaults struct {
	GroupID            string
	DeviceLimit        int // 0 = unlimited
	ResetStrategy      ResetStrategy
	AuditRetentionDays int
}

// ErrBadRetention is an audit retention outside 1..MaxAuditRetentionDays.
var ErrBadRetention = errors.New("panel store: audit retention out of range")

// GetDefaults returns the panel-wide user defaults.
func (s *Store) GetDefaults(ctx context.Context) (Defaults, error) {
	return getDefaults(ctx, s.db)
}

// SetDefaults replaces the panel-wide user defaults. A new device limit
// gives every user without their own a new revision, so nodes pick up the
// limit; a new default group concerns only users created later. An unknown
// group is ErrNotFound, a negative limit ErrBadLimit and an unknown reset
// strategy ErrBadStrategy; an empty one keeps the current default. A zero
// audit retention keeps the current one; one out of range is
// ErrBadRetention.
func (s *Store) SetDefaults(ctx context.Context, d Defaults) error {
	if err := checkLimit(&d.DeviceLimit); err != nil {
		return err
	}
	if d.ResetStrategy != "" && !d.ResetStrategy.Valid() {
		return ErrBadStrategy
	}
	if d.AuditRetentionDays < 0 || d.AuditRetentionDays > MaxAuditRetentionDays {
		return ErrBadRetention
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireGroup(ctx, tx, d.GroupID); err != nil {
			return err
		}
		old, err := getDefaults(ctx, tx)
		if err != nil {
			return err
		}
		if d.ResetStrategy == "" {
			d.ResetStrategy = old.ResetStrategy
		}
		if d.AuditRetentionDays == 0 {
			d.AuditRetentionDays = old.AuditRetentionDays
		}
		if old.DeviceLimit != d.DeviceLimit {
			if err := bumpDefaultLimitUsers(ctx, tx); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO settings(key, value)
VALUES ('default_group', ?), ('default_device_limit', ?), ('default_reset_strategy', ?), ('audit_retention_days', ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			d.GroupID, strconv.Itoa(d.DeviceLimit), string(d.ResetStrategy), strconv.Itoa(d.AuditRetentionDays))
		if err != nil {
			return fmt.Errorf("panel store: set defaults: %w", err)
		}
		return nil
	})
}

// bumpDefaultLimitUsers gives every user who follows the default device
// limit the next revision.
func bumpDefaultLimitUsers(ctx context.Context, tx *sql.Tx) error {
	rev, err := nextRevision(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET revision = ? WHERE device_limit IS NULL`, rev); err != nil {
		return fmt.Errorf("panel store: bump default-limit users: %w", err)
	}
	return nil
}

func getDefaults(ctx context.Context, q execer) (Defaults, error) {
	var d Defaults
	err := q.QueryRowContext(ctx, `
SELECT (SELECT value FROM settings WHERE key = 'default_group'),
       CAST((SELECT value FROM settings WHERE key = 'default_device_limit') AS INTEGER),
       COALESCE((SELECT value FROM settings WHERE key = 'default_reset_strategy'), 'month')`,
	).Scan(&d.GroupID, &d.DeviceLimit, &d.ResetStrategy)
	if err != nil {
		return Defaults{}, fmt.Errorf("panel store: read defaults: %w", err)
	}
	d.AuditRetentionDays, err = auditRetention(ctx, q)
	return d, err
}

// checkLimit rejects a negative device limit; nil means the panel default.
func checkLimit(limit *int) error {
	if limit != nil && *limit < 0 {
		return ErrBadLimit
	}
	return nil
}
