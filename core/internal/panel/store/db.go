package store

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"time"
)

// execer is the part of sqlDB and sqlTx the helpers need, and of the
// *sql.DB and *sql.Tx they wrap.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// rebound passes every statement of raw, a *sql.DB or *sql.Tx, through the
// dialect, so the store's SQL is written once with "?" placeholders.
type rebound[R execer] struct {
	raw R
	d   *dialect
}

// sqlDB is the database handle and sqlTx a transaction, both rebound.
type (
	sqlDB = rebound[*sql.DB]
	sqlTx = rebound[*sql.Tx]
)

func (h *rebound[R]) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return h.raw.ExecContext(ctx, h.d.rebind(query), h.d.args(args)...)
}

func (h *rebound[R]) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return h.raw.QueryContext(ctx, h.d.rebind(query), h.d.args(args)...)
}

func (h *rebound[R]) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return h.raw.QueryRowContext(ctx, h.d.rebind(query), h.d.args(args)...)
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
