package backup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

// Options tune Create.
type Options struct {
	// Key is the panel's sealing key to put in the archive; nil leaves it
	// out, as scheduled snapshots always do.
	Key []byte
	// Passphrase encrypts the archive when set.
	Passphrase string
	// Now is the snapshot's time; zero means time.Now.
	Now time.Time
}

// Create writes a snapshot of st to out while the panel runs. The archive
// appears at out only once complete and synced: it is written to a
// temporary file in out's directory and renamed. The directory is created
// owner-only when missing. A file at out is replaced.
func Create(ctx context.Context, st *store.Store, out string, o Options) (Manifest, error) {
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	m := Manifest{Format: FormatVersion, CreatedAt: o.Now.UTC().Truncate(time.Second), PanelVersion: buildinfo.Version, Source: "sqlite"}
	if st.Postgres() {
		m.Source = "postgres"
	}
	dir := filepath.Dir(out)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return m, fmt.Errorf("backup: %w", err)
	}
	if err := checkSpace(dir, dbSize(st.Path())); err != nil {
		return m, err
	}
	tmpDB, err := tempName(dir, ".veil-snapshot-*.db")
	if err != nil {
		return m, err
	}
	defer removeDB(tmpDB)
	if err := st.Snapshot(ctx, tmpDB); err != nil {
		return m, err
	}
	if m.SchemaVersion, err = inspect(ctx, tmpDB); err != nil {
		return m, err
	}
	partial, err := os.CreateTemp(dir, ".veil-snapshot-*.partial")
	if err != nil {
		return m, fmt.Errorf("backup: %w", err)
	}
	defer func() { _ = os.Remove(partial.Name()) }()
	err = writeArchive(partial, m, tmpDB, o.Key, o.Passphrase)
	if err == nil {
		err = partial.Sync()
	}
	if cerr := partial.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(partial.Name(), out)
	}
	if err != nil {
		return m, fmt.Errorf("backup: write %s: %w", out, err)
	}
	m.HasKey = o.Key != nil
	return m, nil
}

// inspect checks the SQLite file at path and returns its schema version.
func inspect(ctx context.Context, path string) (int, error) {
	db, err := sqlitedb.OpenReadOnly(path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	if err := sqlitedb.IntegrityCheck(ctx, db); err != nil {
		return 0, err
	}
	return sqlitedb.Version(ctx, db)
}

// dbSize is the bytes of a SQLite database with its WAL, 0 when unknown
// (PostgreSQL).
func dbSize(path string) int64 {
	if path == "" {
		return 0
	}
	var n int64
	for _, p := range []string{path, path + "-wal"} {
		if info, err := os.Stat(p); err == nil {
			n += info.Size()
		}
	}
	return n
}

// tempName returns an unused path in dir matching pattern, for a file a
// later step creates (VACUUM INTO refuses an existing one).
func tempName(dir, pattern string) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	name := f.Name()
	_ = f.Close()
	if err := os.Remove(name); err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	return name, nil
}

// removeDB deletes a SQLite file and the journal files beside it.
func removeDB(path string) {
	for _, p := range []string{path, path + "-wal", path + "-shm", path + "-journal"} {
		_ = os.Remove(p)
	}
}
