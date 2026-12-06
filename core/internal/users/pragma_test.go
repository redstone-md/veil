package users

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenAppliesPragmasToEveryConnection(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Holding the first forces the pool to open a second connection.
	for i := 0; i < 2; i++ {
		conn, err := s.db.Conn(ctx)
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

// A transaction that reads before it writes must not fail when another
// connection writes in between: BEGIN IMMEDIATE makes the other writer wait.
func TestWriteTransactionsSerialize(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var rev string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, metaRevision).Scan(&rev); err != nil {
		t.Fatal(err)
	}

	other := make(chan error, 1)
	go func() {
		_, err := s.db.ExecContext(ctx, `UPDATE meta SET value = '7' WHERE key = ?`, metaNextSeq)
		other <- err
	}()
	time.Sleep(100 * time.Millisecond) // let the other writer reach the lock

	if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = '9' WHERE key = ?`, metaRevision); err != nil {
		t.Fatalf("write after read: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-other; err != nil {
		t.Fatalf("concurrent writer: %v", err)
	}
}
