// Package sqlitedb opens the SQLite files behind Veil's stores (pure-Go
// driver, no CGO) and applies their numbered schema migrations.
package sqlitedb

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// Open opens (or creates) the database at path and applies every migration
// not yet recorded in its migrations table. migrations[i] is schema version
// i+1; entries are applied once, in order, and must never be edited after
// release.
func Open(path string, migrations []string) (*sql.DB, error) {
	// Pragmas go in the DSN so every pooled connection gets them. WAL
	// handles concurrent reads plus one writer and survives crashes.
	// busy_timeout makes a writer wait for the write lock. It cannot help
	// a deferred transaction that read first: if another writer commits
	// before its first write, SQLite fails it at once (SQLITE_BUSY_SNAPSHOT),
	// so _txlock=immediate takes the write lock at BEGIN instead. The plain
	// path (no "file:" prefix) keeps Windows drive paths working.
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("sqlitedb: open db: %w", err)
	}
	if err := migrate(db, migrations); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// migrate applies the pending migrations in one write transaction. It is
// BEGIN IMMEDIATE (see the DSN), so the version is read under the write lock:
// processes opening the database at once take turns, and each applies only
// what the one before it left.
func migrate(db *sql.DB, migrations []string) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("sqlitedb: begin migrations: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`
CREATE TABLE IF NOT EXISTS migrations (
    version    INTEGER PRIMARY KEY,
    applied_at INTEGER NOT NULL
)`); err != nil {
		return fmt.Errorf("sqlitedb: ensure migrations table: %w", err)
	}
	var current int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM migrations`).Scan(&current); err != nil {
		return fmt.Errorf("sqlitedb: read schema version: %w", err)
	}
	for i, stmt := range migrations {
		v := i + 1
		if v <= current {
			continue
		}
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("sqlitedb: apply migration v%d: %w", v, err)
		}
		if _, err := tx.Exec(
			`INSERT INTO migrations(version, applied_at) VALUES (?, ?)`,
			v, time.Now().Unix(),
		); err != nil {
			return fmt.Errorf("sqlitedb: record migration v%d: %w", v, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlitedb: commit migrations: %w", err)
	}
	return nil
}
