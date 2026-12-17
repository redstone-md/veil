package store

import (
	"context"
	"database/sql/driver"
	"log/slog"
	"time"
)

// leaderLockKey is the PostgreSQL advisory lock the leading replica holds.
const leaderLockKey = 0x7665696c_6c656164 // "veillead"

// Leadership timing: how often a follower tries to take the lock, and how
// often the leader checks that its locked connection is alive. A leader cut
// off from the database notices within leaderCheck; the server releases the
// lock when the connection drops, so two leaders can overlap by at most
// about that long.
var (
	leaderRetry = 5 * time.Second
	leaderCheck = 5 * time.Second
)

// Lead runs fn while this process leads the replicas that share the
// database, and stops it (by cancelling its context and waiting for it)
// when leadership is lost; it then tries to lead again until ctx is done.
// On SQLite there is one panel and it always leads: fn simply runs.
//
// On PostgreSQL the leader holds a session advisory lock on a connection of
// its own, which it checks every leaderCheck; the lock goes with the
// connection, so a leader that crashes or loses the database frees it.
func (s *Store) Lead(ctx context.Context, log *slog.Logger, fn func(ctx context.Context)) {
	if !s.Postgres() {
		fn(ctx)
		return
	}
	for ctx.Err() == nil {
		if s.leadOnce(ctx, log, fn) && ctx.Err() == nil {
			log.Warn("panel lost leadership; another replica takes over the background work")
		}
		select {
		case <-ctx.Done():
		case <-time.After(leaderRetry):
		}
	}
}

// leadOnce takes the leader lock if it is free and runs fn until the lock's
// connection fails or ctx is done. It reports whether it led.
func (s *Store) leadOnce(ctx context.Context, log *slog.Logger, fn func(ctx context.Context)) bool {
	conn, err := s.db.raw.Conn(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Error("panel leader election: connect", "err", err)
		}
		return false
	}
	// The lock lives on this connection: discard it rather than return it
	// to the pool still holding the lock.
	defer func() {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		_ = conn.Close()
	}()
	var got bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, int64(leaderLockKey)).Scan(&got); err != nil || !got {
		if err != nil && ctx.Err() == nil {
			log.Error("panel leader election: lock", "err", err)
		}
		return false
	}
	log.Info("panel leads: running maintenance, notifications and rate samples here")
	lctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(lctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	tick := time.NewTicker(leaderCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return true
		case <-done:
			return true
		case <-tick.C:
			pctx, pcancel := context.WithTimeout(ctx, leaderCheck)
			err := conn.PingContext(pctx)
			pcancel()
			if err != nil {
				if ctx.Err() == nil {
					log.Error("panel leader election: lock connection lost", "err", err)
				}
				return true
			}
		}
	}
}
