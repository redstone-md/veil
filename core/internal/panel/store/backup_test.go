package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// Snapshot writes a SQLite copy of the panel from either database, which
// opens as a panel with the same users.
func TestSnapshotIsASQLitePanel(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "alice", nil)
	path := filepath.Join(t.TempDir(), "snap.db")
	if err := s.Snapshot(ctx, path); err != nil {
		t.Fatal(err)
	}
	snap, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer snap.Close()
	if got, err := snap.GetUser(ctx, AllWorkspaces(), u.ID); err != nil || string(got.PrivkeySealed) != "sealed-alice" {
		t.Fatalf("user in the snapshot = %+v, %v", got, err)
	}
}

// DataSize gives either database's size, which a snapshot's disk-space
// check needs, and it grows with the data.
func TestDataSizeGrows(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	before, err := s.DataSize(ctx)
	if err != nil || before <= 0 {
		t.Fatalf("empty panel: %d bytes, %v", before, err)
	}
	for i := range 200 {
		mustUser(t, s, fmt.Sprint("user-", i), nil)
	}
	if s.Path() != "" {
		// SQLite grows the file at checkpoints; fold the WAL in first.
		if _, err := s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
			t.Fatal(err)
		}
	}
	if after, err := s.DataSize(ctx); err != nil || after <= before {
		t.Errorf("after 200 users: %d bytes (was %d), %v", after, before, err)
	}
}

// Backup settings default to a daily snapshot keeping 7, and refuse values
// out of range.
func TestBackupSettings(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	got, err := s.GetBackupSettings(ctx)
	if err != nil || got != (BackupSettings{Enabled: true, IntervalHours: 24, Keep: 7}) {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
	want := BackupSettings{Enabled: false, IntervalHours: 6, Keep: 30}
	if err := s.SetBackupSettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetBackupSettings(ctx); err != nil || got != want {
		t.Fatalf("settings = %+v, %v", got, err)
	}
	if err := s.SetBackupSettings(ctx, BackupSettings{IntervalHours: 0, Keep: 7}); !errors.Is(err, ErrBadBackupSetting) {
		t.Fatalf("interval 0: %v", err)
	}
}
