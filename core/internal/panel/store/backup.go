package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
)

// Backup settings bounds and defaults.
const (
	DefaultBackupIntervalHours = 24
	MaxBackupIntervalHours     = 24 * 30
	DefaultBackupKeep          = 7
	MaxBackupKeep              = 365
)

// ErrBadBackupSetting is a backup interval or count out of range.
var ErrBadBackupSetting = errors.New("panel store: backup setting out of range")

// BackupSettings is the schedule of the panel's own snapshots: whether it
// runs, every how many hours, and how many snapshots it keeps.
type BackupSettings struct {
	Enabled       bool
	IntervalHours int
	Keep          int
}

// SchemaVersion is the newest SQLite schema version this build knows. A
// snapshot of a newer one cannot be restored by it.
func SchemaVersion() int { return len(migrations) }

// Path returns the SQLite file of the store, "" on PostgreSQL.
func (s *Store) Path() string { return s.path }

// Snapshot writes a consistent copy of the whole panel to dst as a SQLite
// database, while the panel keeps running. dst must not exist. On SQLite
// it is VACUUM INTO, which reads in one transaction; on PostgreSQL the
// rows are copied (see Copy) from one repeatable-read snapshot into a new
// SQLite file at dst, at this build's schema.
func (s *Store) Snapshot(ctx context.Context, dst string) error {
	if s.db.d.vacuumInto {
		if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, dst); err != nil {
			return fmt.Errorf("panel store: snapshot: %w", err)
		}
		return nil
	}
	out, err := Open(dst)
	if err != nil {
		return err
	}
	_, err = Copy(ctx, s, out)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("panel store: snapshot: %w", err)
	}
	return nil
}

// GetBackupSettings returns the backup schedule: by default on, daily,
// keeping DefaultBackupKeep snapshots.
func (s *Store) GetBackupSettings(ctx context.Context) (BackupSettings, error) {
	var b BackupSettings
	on, err := intSetting(ctx, s.db, "backup_enabled", 1)
	if err != nil {
		return b, err
	}
	b.Enabled = on != 0
	if b.IntervalHours, err = intSetting(ctx, s.db, "backup_interval_hours", DefaultBackupIntervalHours); err != nil {
		return b, err
	}
	b.Keep, err = intSetting(ctx, s.db, "backup_keep", DefaultBackupKeep)
	return b, err
}

// SetBackupSettings replaces the backup schedule. An interval outside
// 1..MaxBackupIntervalHours or a count outside 1..MaxBackupKeep is
// ErrBadBackupSetting.
func (s *Store) SetBackupSettings(ctx context.Context, b BackupSettings) error {
	if b.IntervalHours < 1 || b.IntervalHours > MaxBackupIntervalHours || b.Keep < 1 || b.Keep > MaxBackupKeep {
		return ErrBadBackupSetting
	}
	on := "0"
	if b.Enabled {
		on = "1"
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO settings(key, value)
VALUES ('backup_enabled', ?), ('backup_interval_hours', ?), ('backup_keep', ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, on, strconv.Itoa(b.IntervalHours), strconv.Itoa(b.Keep))
	if err != nil {
		return fmt.Errorf("panel store: set backup settings: %w", err)
	}
	return nil
}
