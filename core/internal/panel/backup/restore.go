package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

// Errors of Restore.
var (
	ErrNewerSchema = errors.New("backup: the snapshot is from a newer panel; upgrade veil first")
	ErrDBExists    = errors.New("backup: the database exists; pass --force to replace it (it is kept as a .bak file)")
	ErrKeyDiffers  = errors.New("backup: the snapshot's key differs from the key file; pass --force to replace it (it is kept as a .bak file)")
	ErrInUse       = errors.New("backup: a running panel holds the database; stop it first")
)

// RestoreOptions say what Restore replaces.
type RestoreOptions struct {
	// From is the snapshot archive.
	From string
	// DB is the SQLite file to restore into.
	DB string
	// SecretPath is where a key in the snapshot goes.
	SecretPath string
	Passphrase string
	// Force replaces an existing database, and a key file that differs
	// from the snapshot's.
	Force bool
	// KnownSchema is the newest schema version this build can open.
	KnownSchema int
	Now         time.Time
}

// Restored is what Restore did.
type Restored struct {
	Manifest Manifest
	// Backup is where the replaced database went, "" when there was none.
	Backup string
	// KeyWritten says the snapshot's key went to SecretPath.
	KeyWritten bool
}

// Restore replaces the database at o.DB with the snapshot at o.From. It
// extracts and checks the snapshot (schema version, integrity) next to the
// database before touching it, refuses while a process has the database
// open, and renames the old database to <db>.<time>.bak. A key in the
// snapshot is written to o.SecretPath when no key file is there; one that
// differs is replaced only with o.Force, keeping the old one as .bak too.
// The restored database is at its snapshot's schema; the panel migrates it
// when it opens it.
func Restore(ctx context.Context, o RestoreOptions) (Restored, error) {
	var res Restored
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	in, err := os.Open(o.From)
	if err != nil {
		return res, fmt.Errorf("backup: %w", err)
	}
	defer in.Close()
	dir := filepath.Dir(o.DB)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return res, fmt.Errorf("backup: %w", err)
	}
	staged, err := tempName(dir, ".veil-restore-*.db")
	if err != nil {
		return res, err
	}
	defer removeDB(staged)
	m, key, err := readArchive(in, staged, o.Passphrase, func(m Manifest) error {
		if m.SchemaVersion > o.KnownSchema {
			return fmt.Errorf("%w (snapshot schema %d, this build %d)", ErrNewerSchema, m.SchemaVersion, o.KnownSchema)
		}
		return nil
	})
	res.Manifest = m
	if err != nil {
		return res, err
	}
	if v, err := inspect(ctx, staged); err != nil {
		return res, err
	} else if v != m.SchemaVersion {
		return res, fmt.Errorf("%w: the database is at schema %d, the manifest says %d", ErrNotSnapshot, v, m.SchemaVersion)
	}
	writeKey, err := keyChange(o, key)
	if err != nil {
		return res, err
	}
	suffix := "." + o.Now.UTC().Format(nameTime) + ".bak"
	if res.Backup, err = setAside(ctx, o.DB, suffix, o.Force); err != nil {
		return res, err
	}
	if err := os.Rename(staged, o.DB); err != nil {
		return res, fmt.Errorf("backup: move the restored database into place: %w", err)
	}
	if writeKey {
		if err := replaceFile(o.SecretPath, key, suffix); err != nil {
			return res, err
		}
		res.KeyWritten = true
	}
	return res, nil
}

// keyChange decides whether the snapshot's key is written: when there is
// one and the key file is missing, or differs and o.Force is set.
func keyChange(o RestoreOptions, key []byte) (bool, error) {
	if key == nil || o.SecretPath == "" {
		return false, nil
	}
	have, err := os.ReadFile(o.SecretPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return true, nil
	case err != nil:
		return false, fmt.Errorf("backup: %w", err)
	case bytes.Equal(bytes.TrimSpace(have), bytes.TrimSpace(key)):
		return false, nil
	case !o.Force:
		return false, ErrKeyDiffers
	}
	return true, nil
}

// setAside renames the database at path, after folding its WAL into it,
// to path+suffix and returns that name; "" when there is no database. It
// holds the database's exclusive lock while it checks, so a running panel
// makes it fail with ErrInUse.
func setAside(ctx context.Context, path, suffix string, force bool) (string, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	db, err := sqlitedb.OpenExclusive(ctx, path)
	if errors.Is(err, sqlitedb.ErrInUse) {
		return "", ErrInUse
	}
	if err != nil {
		return "", err
	}
	if !force {
		_ = db.Close()
		return "", ErrDBExists
	}
	_, err = db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("backup: checkpoint the old database: %w", err)
	}
	if err := os.Rename(path, path+suffix); err != nil {
		return "", fmt.Errorf("backup: keep the old database: %w", err)
	}
	for _, p := range []string{path + "-wal", path + "-shm"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("backup: %w", err)
		}
	}
	return path + suffix, nil
}

// replaceFile writes b to path owner-only, renaming a file already there
// to path+suffix.
func replaceFile(path string, b []byte, suffix string) error {
	if err := os.Rename(path, path+suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("backup: keep the old key: %w", err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return fmt.Errorf("backup: write the key: %w", err)
	}
	return nil
}
