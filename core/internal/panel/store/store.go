// Package store is the panel's SQLite database: users (with sealed private
// keys), nodes, groups, devices, join tokens, per-node usage, admin
// logins and API tokens.
//
// Every user change takes the next value of one global revision counter, so
// a node that remembers the last revision it applied can ask for exactly
// what changed since. Deleted users leave a tombstone at their deletion
// revision for the same reason.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

// Errors returned by Store operations.
var (
	ErrNotFound       = errors.New("panel store: not found")
	ErrDuplicateName  = errors.New("panel store: name already exists")
	ErrDuplicateKey   = errors.New("panel store: pubkey already exists")
	ErrTokenUsed      = errors.New("panel store: join token already used")
	ErrTokenExpired   = errors.New("panel store: join token expired")
	ErrBadCredentials = errors.New("panel store: invalid credentials")
	ErrBadUsage       = errors.New("panel store: negative usage value")
	ErrBadLimit       = errors.New("panel store: negative device limit")
	ErrGroupNotEmpty  = errors.New("panel store: group has nodes")
	ErrDefaultGroup   = errors.New("panel store: group is the default for new users")
	ErrNoGroups       = errors.New("panel store: a node needs a group")
)

// Store is the panel database handle.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) the panel database at path, migrating it to the
// latest schema. The database holds sealed user keys and the admin password
// hash, so a missing parent directory is created root-only (0700) and the
// database files are made owner-only (0600) whatever their mode was.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	if err := restrictDBFiles(path); err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	db, err := sqlitedb.Open(path, migrations)
	if err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	return &Store{db: db}, nil
}

// restrictDBFiles creates the database file owner-only when it is missing
// and sets an existing one, with its -wal and -shm files, to 0600. SQLite
// would create the database under the umask, and creates the other two with
// the database's mode.
func restrictDBFiles(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Close closes the underlying database handle.
func (s *Store) Close() error { return s.db.Close() }

// execer is the part of *sql.DB and *sql.Tx the helpers need.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// inTx runs fn in a write transaction (BEGIN IMMEDIATE) and commits it when
// fn returns nil.
func (s *Store) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("panel store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("panel store: commit: %w", err)
	}
	return nil
}

func currentRevision(ctx context.Context, q execer) (int64, error) {
	var rev int64
	if err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'revision'`).Scan(&rev); err != nil {
		return 0, fmt.Errorf("panel store: read revision: %w", err)
	}
	return rev, nil
}

// nextRevision increments and returns the global revision. Call it inside the
// transaction that writes the change it numbers.
func nextRevision(ctx context.Context, tx *sql.Tx) (int64, error) {
	var rev int64
	err := tx.QueryRowContext(ctx, `UPDATE meta SET value = value + 1 WHERE key = 'revision' RETURNING value`).Scan(&rev)
	if err != nil {
		return 0, fmt.Errorf("panel store: bump revision: %w", err)
	}
	return rev, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

// --- helpers ---

func notFoundIfZero(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("panel store: rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func unixOrNull(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

func timeOrNil(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.Unix(v.Int64, 0)
	return &t
}
