package store

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"time"
)

// execer is the part of sqlDB and sqlTx the helpers need.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// sqlDB is the database handle with every statement passed through the
// dialect, so the store's SQL is written once with "?" placeholders.
type sqlDB struct {
	raw *sql.DB
	d   *dialect
}

func (db *sqlDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return db.raw.ExecContext(ctx, db.d.rebind(query), db.d.args(args)...)
}

func (db *sqlDB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return db.raw.QueryContext(ctx, db.d.rebind(query), db.d.args(args)...)
}

func (db *sqlDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return db.raw.QueryRowContext(ctx, db.d.rebind(query), db.d.args(args)...)
}

// sqlTx is a transaction with the same rewriting as sqlDB.
type sqlTx struct {
	raw *sql.Tx
	d   *dialect
}

func (tx *sqlTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return tx.raw.ExecContext(ctx, tx.d.rebind(query), tx.d.args(args)...)
}

func (tx *sqlTx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return tx.raw.QueryContext(ctx, tx.d.rebind(query), tx.d.args(args)...)
}

func (tx *sqlTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return tx.raw.QueryRowContext(ctx, tx.d.rebind(query), tx.d.args(args)...)
}

// maxTxAttempts bounds how often inTx runs a transaction that keeps losing
// serialization conflicts to concurrent replicas.
const maxTxAttempts = 10

// inTx runs fn in a write transaction and commits it when fn returns nil.
// On SQLite the transaction holds the write lock from BEGIN. On PostgreSQL
// it is SERIALIZABLE, so the read-then-write steps the store relies on
// (the revision counter, a user's usage, a join token's redemption) behave
// as if one replica wrote at a time; a serialization failure is retried
// after a short random backoff, which is why fn must set every result it
// returns through captured variables afresh on each run.
func (s *Store) inTx(ctx context.Context, fn func(tx *sqlTx) error) error {
	for attempt := 1; ; attempt++ {
		err := s.runTx(ctx, fn)
		if err == nil || !s.db.d.retryable(err) || attempt == maxTxAttempts {
			return err
		}
		backoff := time.Duration(rand.Int64N(int64(attempt) * int64(5*time.Millisecond)))
		select {
		case <-ctx.Done():
			return err
		case <-time.After(backoff):
		}
	}
}

func (s *Store) runTx(ctx context.Context, fn func(tx *sqlTx) error) error {
	raw, err := s.db.raw.BeginTx(ctx, s.db.d.txOptions)
	if err != nil {
		return fmt.Errorf("panel store: begin: %w", err)
	}
	defer func() { _ = raw.Rollback() }()
	if err := fn(&sqlTx{raw: raw, d: s.db.d}); err != nil {
		return err
	}
	if err := raw.Commit(); err != nil {
		return fmt.Errorf("panel store: commit: %w", err)
	}
	return nil
}
