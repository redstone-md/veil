// Package pgdb opens the PostgreSQL database behind the panel when it runs
// as several replicas (pgx through database/sql, no CGO) and applies its
// numbered schema migrations.
package pgdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver
)

// migrateLockKey is the advisory lock that makes replicas starting at once
// take turns applying migrations.
const migrateLockKey = 0x7665696c_6d696772 // "veilmigr"

// Pool limits: enough for one panel's API, sync and background loops
// without exhausting a shared server's max_connections.
const (
	maxOpenConns    = 20
	maxIdleConns    = 5
	connMaxIdleTime = 5 * time.Minute
)

// IsURL reports whether dsn names a PostgreSQL database rather than a file.
func IsURL(dsn string) bool {
	return strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://")
}

// Open connects to the database at url and migrates it (see Migrate).
func Open(ctx context.Context, url string, migrations []string) (*sql.DB, error) {
	db, err := Connect(url)
	if err != nil {
		return nil, err
	}
	if err := Migrate(ctx, db, migrations); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

// Connect returns a pool for the database at url, as is: nothing is
// migrated, and no connection is made until one is needed.
func Connect(url string) (*sql.DB, error) {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, fmt.Errorf("pgdb: open db: %w", err)
	}
	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(maxIdleConns)
	db.SetConnMaxIdleTime(connMaxIdleTime)
	return db, nil
}

// Migrate applies every migration not yet recorded in the database's
// migrations table: migrations[i] is schema version i+1; entries are
// applied once, in order, and must never be edited after release. The
// pending ones go in one transaction under an advisory lock, so replicas
// opening the database at once take turns and each applies only what the
// one before it left. DDL is transactional in PostgreSQL: a failed
// migration leaves the schema as it was.
func Migrate(ctx context.Context, db *sql.DB, migrations []string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("pgdb: begin migrations: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(migrateLockKey)); err != nil {
		return fmt.Errorf("pgdb: lock migrations: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS migrations (
    version    BIGINT PRIMARY KEY,
    applied_at BIGINT NOT NULL
)`); err != nil {
		return fmt.Errorf("pgdb: ensure migrations table: %w", err)
	}
	var current int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM migrations`).Scan(&current); err != nil {
		return fmt.Errorf("pgdb: read schema version: %w", err)
	}
	if current > len(migrations) {
		return fmt.Errorf("pgdb: database schema v%d is newer than this binary (v%d)", current, len(migrations))
	}
	for i, stmt := range migrations {
		v := i + 1
		if v <= current {
			continue
		}
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("pgdb: apply migration v%d: %w", v, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO migrations(version, applied_at) VALUES ($1, $2)`, v, time.Now().Unix()); err != nil {
			return fmt.Errorf("pgdb: record migration v%d: %w", v, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("pgdb: commit migrations: %w", err)
	}
	return nil
}

// SQLState returns the SQLSTATE code of a PostgreSQL error, or "".
func SQLState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// UniqueConstraint returns the name of the primary key, UNIQUE constraint
// or unique index a PostgreSQL unique violation broke, or ok false for any
// other error. Unlike the message and its detail, the name is never
// translated, so it reads the same whatever the server's lc_messages.
func UniqueConstraint(err error) (name string, ok bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return "", false
	}
	return pgErr.ConstraintName, true
}

// UniqueKeys maps the name of every unique index in the current schema
// (a primary key's, a UNIQUE constraint's or one made by CREATE UNIQUE
// INDEX) to its table and columns, as "table.column" or
// "table.column1,column2". A constraint's index has the constraint's name,
// so the map resolves what UniqueConstraint returns.
func UniqueKeys(ctx context.Context, db *sql.DB) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `
SELECT i.relname, t.relname || '.' || string_agg(a.attname, ',' ORDER BY k.ord)
FROM pg_index x
JOIN pg_class i ON i.oid = x.indexrelid
JOIN pg_class t ON t.oid = x.indrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
CROSS JOIN LATERAL unnest(x.indkey) WITH ORDINALITY AS k(attnum, ord)
JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k.attnum
WHERE x.indisunique AND n.nspname = current_schema()
GROUP BY i.relname, t.relname`)
	if err != nil {
		return nil, fmt.Errorf("pgdb: list unique keys: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, cols string
		if err := rows.Scan(&name, &cols); err != nil {
			return nil, fmt.Errorf("pgdb: list unique keys: %w", err)
		}
		out[name] = cols
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pgdb: list unique keys: %w", err)
	}
	return out, nil
}

// Redact returns dsn with any password replaced, for logs and messages.
func Redact(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return "postgres://(unparsable URL)"
	}
	if q := u.Query(); q.Has("password") {
		q.Set("password", "xxxxx")
		u.RawQuery = q.Encode()
	}
	return u.Redacted()
}
