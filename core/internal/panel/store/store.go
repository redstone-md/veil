// Package store is the panel's database, SQLite or PostgreSQL: users (with
// sealed private keys), nodes, groups, devices, join tokens, per-node
// usage, admin logins, sessions and API tokens.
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

	"github.com/redstone-md/veil/core/internal/pgdb"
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
	db *sqlDB
	// path is the SQLite file, "" on PostgreSQL.
	path string
}

// openTimeout bounds connecting to PostgreSQL and migrating it.
const openTimeout = time.Minute

// Open opens the panel database named by dsn, migrating it to the latest
// schema: a postgres:// or postgresql:// URL is a PostgreSQL database that
// several panel replicas may share, anything else the path of a SQLite file.
//
// A SQLite file holds sealed user keys and the admin password hash, so a
// missing parent directory is created root-only (0700) and the database
// files are made owner-only (0600) whatever their mode was.
func Open(dsn string) (*Store, error) {
	if pgdb.IsURL(dsn) {
		ctx, cancel := context.WithTimeout(context.Background(), openTimeout)
		defer cancel()
		s, err := connectPostgres(dsn)
		if err != nil {
			return nil, err
		}
		if err := s.migratePostgres(ctx); err != nil {
			return nil, errors.Join(err, s.Close())
		}
		return s, nil
	}
	if err := os.MkdirAll(filepath.Dir(dsn), 0o700); err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	if err := restrictDBFiles(dsn); err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	db, err := sqlitedb.Open(dsn, migrations)
	if err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	return &Store{db: &sqlDB{raw: db, d: sqliteDialect}, path: dsn}, nil
}

// OpenLockedOut opens the PostgreSQL panel database at url, as Open does,
// for a tool that rewrites it while the panel is stopped, and holds the
// leader lock (see LockOut) until release. The lock is taken before the
// schema is migrated: while a replica leads, the database is
// ErrReplicaRunning and left as it was. Builds from before the leader lock
// was made per schema (see schemaLockArgs) take another lock and are not
// seen; none of them was released.
func OpenLockedOut(ctx context.Context, url string) (_ *Store, release func(), err error) {
	s, err := connectPostgres(url)
	if err != nil {
		return nil, nil, err
	}
	if release, err = s.LockOut(ctx); err == nil {
		if err = s.migratePostgres(ctx); err != nil {
			release()
		}
	}
	if err != nil {
		return nil, nil, errors.Join(err, s.Close())
	}
	return s, release, nil
}

// connectPostgres opens the PostgreSQL database at url without migrating
// it; migratePostgres makes it usable.
func connectPostgres(url string) (*Store, error) {
	db, err := pgdb.Connect(url)
	if err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	d := *postgresDialect
	return &Store{db: &sqlDB{raw: db, d: &d}}, nil
}

// migratePostgres brings a store connectPostgres opened to this build's
// schema and reads that schema's unique keys, which name the constraint a
// write breaks.
func (s *Store) migratePostgres(ctx context.Context) error {
	if err := pgdb.Migrate(ctx, s.db.raw, pgMigrations); err != nil {
		return fmt.Errorf("panel store: %w", err)
	}
	var err error
	if s.db.d.uniques, err = pgdb.UniqueKeys(ctx, s.db.raw); err != nil {
		return fmt.Errorf("panel store: %w", err)
	}
	return nil
}

// ErrSchemaVersion is returned by OpenSource for a database at another
// schema version than this build's.
var ErrSchemaVersion = errors.New("panel store: the database is at another schema version than this panel")

// OpenSource opens the SQLite panel database at path, which must exist, to
// copy out of it (see Copy) while its panel is stopped. It holds SQLite's
// exclusive lock until Close, so the panel cannot start writing meanwhile,
// and fails with sqlitedb.ErrInUse while a panel has the database open.
// Unlike Open it leaves the file as it is: no migrations, no change of
// mode. A database at another schema than this build's is ErrSchemaVersion.
func OpenSource(ctx context.Context, path string) (*Store, error) {
	db, err := sqlitedb.OpenExclusive(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	v, err := sqlitedb.Version(ctx, db)
	if err == nil && v != SchemaVersion() {
		err = fmt.Errorf("%w: %s is at v%d, this panel at v%d", ErrSchemaVersion, path, v, SchemaVersion())
	}
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db: &sqlDB{raw: db, d: sqliteDialect}, path: path}, nil
}

// Postgres reports whether the store is on PostgreSQL, where several panel
// replicas may share it.
func (s *Store) Postgres() bool { return s.db.d.postgres() }

// Driver names the store's database driver, "sqlite" or "postgres", as a
// backup records its source.
func (s *Store) Driver() string { return s.db.d.name }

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
func (s *Store) Close() error { return s.db.raw.Close() }

func currentRevision(ctx context.Context, q execer) (int64, error) {
	var rev int64
	if err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'revision'`).Scan(&rev); err != nil {
		return 0, fmt.Errorf("panel store: read revision: %w", err)
	}
	return rev, nil
}

// nextRevision increments and returns the global revision. Call it inside the
// transaction that writes the change it numbers.
func nextRevision(ctx context.Context, tx *sqlTx) (int64, error) {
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

// classifyNameErr reads err from writing a row whose name is unique in
// column ("table.name"): a unique violation there is ErrDuplicateName,
// anything else a failed write of what (such as "group").
func classifyNameErr(d *dialect, err error, column, what, name string) error {
	switch {
	case err == nil:
		return nil
	case d.isUnique(err, column):
		return fmt.Errorf("%w: %s", ErrDuplicateName, name)
	default:
		return fmt.Errorf("panel store: write %s: %w", what, err)
	}
}

// deletion is one DELETE statement of deleteAll with its arguments.
type deletion struct {
	sql  string
	args []any
}

// deleteAll runs dels in tx and returns how many rows they removed. A
// failure is wrapped as op, such as "prune usage".
func deleteAll(ctx context.Context, tx *sqlTx, op string, dels ...deletion) (int64, error) {
	var removed int64
	for _, del := range dels {
		res, err := tx.ExecContext(ctx, del.sql, del.args...)
		if err != nil {
			return 0, fmt.Errorf("panel store: %s: %w", op, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("panel store: %s: %w", op, err)
		}
		removed += n
	}
	return removed, nil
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
