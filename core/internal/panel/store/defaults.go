package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
)

// Defaults are the panel-wide settings for users: the group a new user joins
// when none is given and the device limit of a user without an override.
type Defaults struct {
	GroupID     string
	DeviceLimit int // 0 = unlimited
}

// GetDefaults returns the panel-wide user defaults.
func (s *Store) GetDefaults(ctx context.Context) (Defaults, error) {
	return getDefaults(ctx, s.db)
}

// SetDefaults replaces the panel-wide user defaults. A new device limit
// gives every user without their own a new revision, so nodes pick up the
// limit; a new default group concerns only users created later. An unknown
// group is ErrNotFound and a negative limit ErrBadLimit.
func (s *Store) SetDefaults(ctx context.Context, d Defaults) error {
	if err := checkLimit(&d.DeviceLimit); err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := requireGroup(ctx, tx, d.GroupID); err != nil {
			return err
		}
		old, err := getDefaults(ctx, tx)
		if err != nil {
			return err
		}
		if old.DeviceLimit != d.DeviceLimit {
			if err := bumpDefaultLimitUsers(ctx, tx); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO settings(key, value) VALUES ('default_group', ?), ('default_device_limit', ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, d.GroupID, strconv.Itoa(d.DeviceLimit))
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
       CAST((SELECT value FROM settings WHERE key = 'default_device_limit') AS INTEGER)`,
	).Scan(&d.GroupID, &d.DeviceLimit)
	if err != nil {
		return Defaults{}, fmt.Errorf("panel store: read defaults: %w", err)
	}
	return d, nil
}

// checkLimit rejects a negative device limit; nil means the panel default.
func checkLimit(limit *int) error {
	if limit != nil && *limit < 0 {
		return ErrBadLimit
	}
	return nil
}
