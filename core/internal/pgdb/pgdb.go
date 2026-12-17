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

// Open connects to the database at url and applies every migration not yet
// recorded in its migrations table. migrations[i] is schema version i+1;
// entries are applied once, in order, and must never be edited after
// release.
func Open(ctx context.Context, url string, migrations []string) (*sql.DB, error) {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, fmt.Errorf("pgdb: open db: %w", err)
	}
	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(maxIdleConns)
	db.SetConnMaxIdleTime(connMaxIdleTime)
	if err := migrate(ctx, db, migrations); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// migrate applies the pending migrations in one transaction under an
// advisory lock, so replicas opening the database at once take turns and
// each applies only what the one before it left. DDL is transactional in
// PostgreSQL: a failed migration leaves the schema as it was.
func migrate(ctx context.Context, db *sql.DB, migrations []string) error {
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

// UniqueColumns returns the table and the comma-separated columns of a
// PostgreSQL unique violation (primary key or UNIQUE), read from its detail
// "Key (a, b)=(...) already exists.", or ok false for any other error.
func UniqueColumns(err error) (table, columns string, ok bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return "", "", false
	}
	cols, _, found := strings.Cut(strings.TrimPrefix(pgErr.Detail, "Key ("), ")=")
	if !found {
		return pgErr.TableName, "", true
	}
	return pgErr.TableName, cols, true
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
