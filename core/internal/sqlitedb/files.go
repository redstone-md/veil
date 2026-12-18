package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// ErrInUse is returned by OpenExclusive while another connection, such as
// a running panel, has the database open.
var ErrInUse = errors.New("sqlitedb: the database is in use by another process")

// OpenExclusive opens the database at path holding SQLite's exclusive lock
// until the handle is closed, so no other process can read or write it
// meanwhile. It fails with ErrInUse at once when another process has the
// database open: a WAL-mode connection keeps a lock that blocks this one.
// No migrations are applied.
func OpenExclusive(ctx context.Context, path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(0)&_pragma=locking_mode(EXCLUSIVE)")
	if err != nil {
		return nil, fmt.Errorf("sqlitedb: open db: %w", err)
	}
	// The lock belongs to one connection: keep every statement on it.
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "BEGIN EXCLUSIVE; COMMIT"); err != nil {
		_ = db.Close()
		if strings.Contains(err.Error(), "SQLITE_BUSY") || strings.Contains(err.Error(), "locked") {
			return nil, ErrInUse
		}
		return nil, fmt.Errorf("sqlitedb: lock db: %w", err)
	}
	return db, nil
}

// OpenReadOnly opens the database at path for reading only, without
// migrations, for inspecting a copy such as a snapshot.
func OpenReadOnly(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("sqlitedb: open db: %w", err)
	}
	return db, nil
}

// IntegrityCheck runs PRAGMA integrity_check and returns an error naming
// the first problems it reports.
func IntegrityCheck(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return fmt.Errorf("sqlitedb: integrity check: %w", err)
	}
	defer rows.Close()
	var problems []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return fmt.Errorf("sqlitedb: integrity check: %w", err)
		}
		if line != "ok" {
			problems = append(problems, line)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("sqlitedb: integrity check: %w", err)
	}
	if len(problems) > 0 {
		return fmt.Errorf("sqlitedb: integrity check failed: %s", strings.Join(problems, "; "))
	}
	return nil
}

// Version returns the schema version the migrations table records, 0 for
// a database without one.
func Version(ctx context.Context, db *sql.DB) (int, error) {
	var v int
	err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM migrations`).Scan(&v)
	if err != nil && strings.Contains(err.Error(), "no such table") {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("sqlitedb: read schema version: %w", err)
	}
	return v, nil
}
