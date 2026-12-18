package backup

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/pgdb"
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
	// DB is the SQLite file, or the PostgreSQL URL, to restore into.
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
	// Backup is where the replaced database went, "" when there was none:
	// a copy of the SQLite file, or a snapshot of the PostgreSQL panel.
	Backup string
	// KeyWritten says the snapshot's key went to SecretPath.
	KeyWritten bool
}

// Restore replaces the database at o.DB with the snapshot at o.From. It
// extracts and checks the snapshot (schema version, integrity) next to the
// database before touching it, refuses while a process has the database
// open, keeps a copy of the old database as <db>.<time>.bak, and copies
// the snapshot into the database file in place, holding its exclusive lock
// throughout. A key in the snapshot is written to o.SecretPath when no key
// file is there; one that differs is replaced only with o.Force, keeping
// the old one as .bak too.
// The restored database is at its snapshot's schema; the panel migrates it
// when it opens it.
//
// A PostgreSQL URL in o.DB is restored into as restorePostgres says.
func Restore(ctx context.Context, o RestoreOptions) (Restored, error) {
	var res Restored
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	// The snapshot is staged beside the SQLite file, so it is copied in on
	// one file system, or for PostgreSQL in a private temporary directory.
	var dir string
	if pgdb.IsURL(o.DB) {
		tmp, err := os.MkdirTemp("", "veil-restore-*")
		if err != nil {
			return res, fmt.Errorf("backup: %w", err)
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		dir = tmp
	} else {
		dir = filepath.Dir(o.DB)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return res, fmt.Errorf("backup: %w", err)
		}
	}
	staged, err := tempName(dir, ".veil-restore-*.db")
	if err != nil {
		return res, err
	}
	defer removeDB(staged)
	m, key, err := stage(ctx, o, staged)
	res.Manifest = m
	if err != nil {
		return res, err
	}
	writeKey, err := keyChange(o, key)
	if err != nil {
		return res, err
	}
	// The key is staged beside its file before anything changes, so a key
	// that cannot be written leaves the panel as it was.
	var stagedKey string
	if writeKey {
		if stagedKey, err = stageKey(o.SecretPath, key); err != nil {
			return res, err
		}
		defer func() { _ = os.Remove(stagedKey) }()
	}
	suffix := "." + o.Now.UTC().Format(nameTime) + ".bak"
	if pgdb.IsURL(o.DB) {
		res.Backup, err = restorePostgres(ctx, o, staged, stagedKey, suffix)
	} else {
		res.Backup, err = restoreSQLite(ctx, o, staged, stagedKey, suffix)
	}
	if err != nil {
		return res, err
	}
	res.KeyWritten = stagedKey != ""
	return res, nil
}

// stage extracts the snapshot at o.From into the SQLite file staged and
// checks it: a schema this build knows, matching the manifest, and a
// sound database. It returns the manifest and the key the snapshot holds.
func stage(ctx context.Context, o RestoreOptions, staged string) (Manifest, []byte, error) {
	in, err := os.Open(o.From)
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("backup: %w", err)
	}
	defer in.Close()
	m, key, err := readArchive(in, staged, o.Passphrase, func(m Manifest) error {
		if m.SchemaVersion > o.KnownSchema {
			return fmt.Errorf("%w (snapshot schema %d, this build %d)", ErrNewerSchema, m.SchemaVersion, o.KnownSchema)
		}
		return nil
	})
	if err != nil {
		return m, nil, err
	}
	if v, err := inspect(ctx, staged); err != nil {
		return m, nil, err
	} else if v != m.SchemaVersion {
		return m, nil, fmt.Errorf("%w: the database is at schema %d, the manifest says %d", ErrNotSnapshot, v, m.SchemaVersion)
	}
	return m, key, nil
}

// restoreSQLite replaces the SQLite database o.DB with the staged one
// under the database's exclusive lock (see replaceLocked).
func restoreSQLite(ctx context.Context, o RestoreOptions, staged, stagedKey, suffix string) (string, error) {
	db, err := sqlitedb.OpenExclusive(ctx, o.DB)
	if errors.Is(err, sqlitedb.ErrInUse) {
		return "", ErrInUse
	}
	if err != nil {
		return "", err
	}
	kept, err := replaceLocked(ctx, db, o, staged, stagedKey, suffix)
	if cerr := db.Close(); cerr != nil {
		err = errors.Join(err, fmt.Errorf("backup: close the database: %w", cerr))
	}
	return kept, err
}

// restorePostgres copies the staged snapshot into the PostgreSQL panel at
// o.DB, holding the leader lock so no replica leads meanwhile (ErrInUse
// while one does; every replica should be stopped). The lock comes first:
// a refused restore has not migrated the schema either. An empty schema is
// migrated and filled; one that holds a panel is replaced only with
// o.Force, after a snapshot of it is kept beside the key (in the working
// directory when o.SecretPath is "") as panel-postgres+suffix, whose name
// is returned. The copy is one transaction, so on failure the database is
// as it was, and so is the key.
func restorePostgres(ctx context.Context, o RestoreOptions, staged, stagedKey, suffix string) (kept string, err error) {
	dst, release, err := store.OpenLockedOut(ctx, o.DB)
	if errors.Is(err, store.ErrReplicaRunning) {
		return "", ErrInUse
	}
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, dst.Close()) }()
	defer release()
	// Opening migrates the staged copy of an older snapshot to this build's
	// schema, which the target is at.
	src, err := store.Open(staged)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, src.Close()) }()
	keep := func() (string, error) {
		empty, err := dst.Empty(ctx)
		switch {
		case err != nil:
			return "", err
		case empty:
			return "", nil
		case !o.Force:
			return "", ErrDBExists
		}
		kept := filepath.Join(filepath.Dir(o.SecretPath), "panel-postgres"+suffix)
		if _, err := Create(ctx, dst, kept, Options{Now: o.Now}); err != nil {
			return "", fmt.Errorf("backup: keep the old database: %w", err)
		}
		return kept, nil
	}
	return replaceKeeping(o, stagedKey, suffix, keep, func() error {
		if _, err := store.Replace(ctx, src, dst); err != nil {
			return fmt.Errorf("backup: restore the database: %w", err)
		}
		return nil
	})
}

// replaceKeeping does the part of a restore that changes the panel, in
// the order that lets a failure undo it: keep saves a copy of the old
// database and returns its name ("" when there was nothing to keep), the
// staged key, when there is one, takes the key file's place, and replace
// copies the snapshot into the database. When swapping the key or replace
// fails, the key is put back and the kept copy removed; keep cleans up
// after its own failure.
func replaceKeeping(o RestoreOptions, stagedKey, suffix string, keep func() (string, error), replace func() error) (kept string, err error) {
	if kept, err = keep(); err != nil {
		return "", err
	}
	if stagedKey != "" {
		var undo func() error
		if undo, err = swapKey(o.SecretPath, stagedKey, suffix); err != nil {
			return "", errors.Join(err, discard(kept))
		}
		defer func() {
			if err != nil {
				err = errors.Join(err, undo())
			}
		}()
	}
	if err = replace(); err != nil {
		return "", errors.Join(err, discard(kept))
	}
	return kept, nil
}

// replaceLocked does the part of Restore that changes the panel, on db,
// which holds the database's exclusive lock: a panel starting meanwhile
// finds the database locked, rather than opening a file about to change.
// It keeps a copy of the old database, when there is one, as o.DB+suffix
// and returns that name, moves the staged key, when there is one, to its
// file, and copies the staged snapshot into the database file in place.
// On failure the key and the database's contents are as they were; where
// there was no database, an empty one is left.
func replaceLocked(ctx context.Context, db *sql.DB, o RestoreOptions, staged, stagedKey, suffix string) (string, error) {
	keep := func() (string, error) {
		// OpenExclusive creates an empty database where none was; one with
		// anything in it is kept.
		var objects int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&objects); err != nil {
			return "", fmt.Errorf("backup: read the database: %w", err)
		}
		switch {
		case objects == 0:
			return "", nil
		case !o.Force:
			return "", ErrDBExists
		}
		// Out of WAL mode the snapshot restores whatever its page size,
		// and the WAL is folded in first. The panel turns WAL on again
		// when it opens the database.
		if _, err := db.ExecContext(ctx, "PRAGMA journal_mode=DELETE"); err != nil {
			return "", fmt.Errorf("backup: checkpoint the old database: %w", err)
		}
		kept := o.DB + suffix
		if _, err := db.ExecContext(ctx, "VACUUM INTO ?", kept); err != nil {
			return "", errors.Join(fmt.Errorf("backup: keep the old database: %w", err), discard(kept))
		}
		return kept, nil
	}
	return replaceKeeping(o, stagedKey, suffix, keep, func() error { return copyInto(ctx, db, staged) })
}

// discard removes the copy of a database a failed restore did not
// replace; "" is none.
func discard(kept string) error {
	if kept == "" {
		return nil
	}
	if err := os.Remove(kept); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("backup: %w", err)
	}
	return nil
}

// copyInto replaces the contents of db, on its one connection, with the
// SQLite database at src, using SQLite's online backup in one transaction:
// on failure db is unchanged.
func copyInto(ctx context.Context, db *sql.DB, src string) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("backup: restore the database: %w", err)
	}
	defer func() { _ = conn.Close() }()
	err = conn.Raw(func(dc any) error {
		r, ok := dc.(interface {
			NewRestore(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("the SQLite driver cannot restore in place")
		}
		b, err := r.NewRestore(src)
		if err != nil {
			return err
		}
		_, err = b.Step(-1)
		if ferr := b.Finish(); err == nil {
			err = ferr
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("backup: restore the database: %w", err)
	}
	return nil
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

// stageKey writes b to a new owner-only file beside path and returns its
// name.
func stageKey(path string, b []byte) (string, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("backup: write the key: %w", err)
	}
	f, err := os.CreateTemp(dir, ".veil-restore-*.key")
	if err != nil {
		return "", fmt.Errorf("backup: write the key: %w", err)
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("backup: write the key: %w", err)
	}
	return f.Name(), nil
}

// swapKey moves the staged key to path, renaming a key already there to
// path+suffix, and returns how to undo that. When the move fails the old
// key goes back.
func swapKey(path, staged, suffix string) (undo func() error, err error) {
	old := true
	if err := os.Rename(path, path+suffix); errors.Is(err, fs.ErrNotExist) {
		old = false
	} else if err != nil {
		return nil, fmt.Errorf("backup: keep the old key: %w", err)
	}
	if err := os.Rename(staged, path); err != nil {
		if old {
			_ = os.Rename(path+suffix, path)
		}
		return nil, fmt.Errorf("backup: write the key: %w", err)
	}
	return func() error {
		var err error
		if old {
			err = os.Rename(path+suffix, path)
		} else {
			err = os.Remove(path)
		}
		if err != nil {
			return fmt.Errorf("backup: put the old key back: %w", err)
		}
		return nil
	}, nil
}
