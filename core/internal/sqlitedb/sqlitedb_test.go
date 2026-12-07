package sqlitedb

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

var testMigrations = []string{`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO meta(key, value) VALUES ('a', '0'), ('b', '0');`}

func TestOpenAppliesPragmasToEveryConnection(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "t.db"), testMigrations)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Holding the first forces the pool to open a second connection.
	for i := 0; i < 2; i++ {
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		for pragma, want := range map[string]int{"busy_timeout": 5000, "foreign_keys": 1} {
			var got int
			if err := conn.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
				t.Fatalf("conn %d: %s = %d, %v; want %d", i, pragma, got, err, want)
			}
		}
	}
}

func TestReopenKeepsMigrationsApplied(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	for i := 0; i < 2; i++ {
		db, err := Open(path, testMigrations)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		db.Close()
	}
}

// A transaction that reads before it writes must not fail when another
// connection writes in between: BEGIN IMMEDIATE makes the other writer wait.
func TestWriteTransactionsSerialize(t *testing.T) {
	ctx := context.Background()
	db, err := Open(filepath.Join(t.TempDir(), "t.db"), testMigrations)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var v string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'a'`).Scan(&v); err != nil {
		t.Fatal(err)
	}

	other := make(chan error, 1)
	go func() {
		_, err := db.ExecContext(ctx, `UPDATE meta SET value = '7' WHERE key = 'b'`)
		other <- err
	}()
	time.Sleep(100 * time.Millisecond) // let the other writer reach the lock

	if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = '9' WHERE key = 'a'`); err != nil {
		t.Fatalf("write after read: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-other; err != nil {
		t.Fatalf("concurrent writer: %v", err)
	}
}

// Processes opening a database at once after an upgrade must not both apply
// the new migration: the second would fail on a table that already exists.
func TestConcurrentOpensMigrateOnce(t *testing.T) {
	upgraded := append(testMigrations[:1:1], `CREATE TABLE extra (id INTEGER PRIMARY KEY);`)
	for round := 0; round < 5; round++ {
		path := filepath.Join(t.TempDir(), "t.db")
		db, err := Open(path, testMigrations)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		const openers = 8
		errs := make(chan error, openers)
		start := make(chan struct{})
		for i := 0; i < openers; i++ {
			go func() {
				<-start
				db, err := Open(path, upgraded)
				if err == nil {
					err = db.Close()
				}
				errs <- err
			}()
		}
		close(start)
		for i := 0; i < openers; i++ {
			if err := <-errs; err != nil {
				t.Fatalf("round %d: concurrent open: %v", round, err)
			}
		}
	}
}
