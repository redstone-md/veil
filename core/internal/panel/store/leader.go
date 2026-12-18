package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"
)

// schemaLockArgs are the arguments of a PostgreSQL advisory lock call
// that belongs to the panel's own schema: $1, the lock's key, then the
// schema's hash. Advisory locks belong to the whole database, so panels in
// two schemas of one database would otherwise share each lock.
const schemaLockArgs = `$1, hashtext(current_schema())`

// leaderLockKey is the key of the PostgreSQL advisory lock the leading
// replica holds (see schemaLockArgs).
const leaderLockKey int32 = 0x7665696c // "veil"

// Leadership timing. A follower tries to take the lock every leaderRetry.
// The leader pings its locked connection every leaderCheck and stops
// leading once a ping fails or takes longer than that, so it notices a lost
// database within two leaderCheck. The server frees the lock only when it
// ends the leader's session: at once when the connection closes, else when
// the session has been idle for leaderLease, which a live leader's pings
// never let happen. leaderLease is longer than the leader takes to notice,
// so a leader cut off from the database stops before another takes over.
var (
	leaderRetry = 5 * time.Second
	leaderCheck = 5 * time.Second
	leaderLease = 15 * time.Second
)

// leaderSessionSQL sets, on the leader's connection, how soon the server
// ends the session of a leader that stopped answering without closing it
// (a host that vanished or hung): idle_session_timeout, the lease ($1, in
// milliseconds), and TCP keepalives and tcp_user_timeout, which drop a
// dead peer within about 20 seconds even mid-reply. A setting the server
// lacks is skipped: PostgreSQL 13 has no idle_session_timeout, so there
// the keepalives alone bound the takeover.
const leaderSessionSQL = `SELECT set_config(name, setting, false) FROM (VALUES
    ('idle_session_timeout', $1::text), ('tcp_keepalives_idle', '5'), ('tcp_keepalives_interval', '5'),
    ('tcp_keepalives_count', '3'), ('tcp_user_timeout', '20000')) AS s(name, setting)
WHERE name IN (SELECT name FROM pg_settings)`

// Lead runs fn while this process leads the replicas that share the
// database, and stops it (by cancelling its context and waiting for it)
// when leadership is lost; it then tries to lead again until ctx is done.
// On SQLite there is one panel and it always leads: fn simply runs.
//
// On PostgreSQL the leader holds a session advisory lock on a connection of
// its own (see lockLeader), which it pings every leaderCheck.
func (s *Store) Lead(ctx context.Context, log *slog.Logger, fn func(ctx context.Context)) {
	if !s.db.d.shared {
		fn(ctx)
		return
	}
	for ctx.Err() == nil {
		s.leadOnce(ctx, log, fn)
		select {
		case <-ctx.Done():
		case <-time.After(leaderRetry):
		}
	}
}

// leadOnce takes the leader lock if it is free and runs fn until the lock's
// connection fails, fn returns or ctx is done.
func (s *Store) leadOnce(ctx context.Context, log *slog.Logger, fn func(ctx context.Context)) {
	conn, err := s.lockLeader(ctx)
	if err != nil && ctx.Err() == nil {
		log.Error("panel leader election", "err", err)
	}
	if conn == nil {
		return
	}
	// The lock lives on this connection: discard it rather than return it
	// to the pool still holding the lock.
	defer dropConn(conn)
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
			return
		case <-done:
			if ctx.Err() == nil {
				log.Warn("panel background work stopped on its own; leadership released")
			}
			return
		case <-tick.C:
			pctx, pcancel := context.WithTimeout(ctx, leaderCheck)
			err := conn.PingContext(pctx)
			pcancel()
			if err != nil {
				if ctx.Err() == nil {
					log.Warn("panel lost leadership; another replica takes over the background work", "err", err)
				}
				return
			}
		}
	}
}

// lockLeader takes the leader lock on a connection of its own, set up by
// leaderSessionSQL, and returns that connection, or nil when another
// replica holds the lock.
func (s *Store) lockLeader(ctx context.Context) (*sql.Conn, error) {
	lease := strconv.FormatInt(leaderLease.Milliseconds(), 10)
	return s.lockOn(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, leaderSessionSQL, lease); err != nil {
			return fmt.Errorf("set up the session: %w", err)
		}
		return nil
	})
}

// lockOn takes the leader lock on a connection of its own, first set up by
// setup, and returns that connection, or nil when another session holds
// the lock.
func (s *Store) lockOn(ctx context.Context, setup func(*sql.Conn) error) (*sql.Conn, error) {
	conn, err := s.db.raw.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	var got bool
	if err = setup(conn); err == nil {
		if err = conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(`+schemaLockArgs+`)`, leaderLockKey).Scan(&got); err != nil {
			err = fmt.Errorf("lock: %w", err)
		}
	}
	if err != nil || !got {
		dropConn(conn)
		return nil, err
	}
	return conn, nil
}

// dropConn closes a connection that holds session state, a lock or
// settings, so the pool does not hand it out again.
func dropConn(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()
}

// ErrReplicaRunning is returned by LockOut while a panel replica leads on
// the database.
var ErrReplicaRunning = errors.New("panel store: a panel replica is running on the database")

// LockOut takes the leader lock for a tool that rewrites a PostgreSQL
// panel's database while the panel is stopped, and returns how to release
// it. While a replica leads it is ErrReplicaRunning; a replica that runs
// without leading, a moment after it starts, is not seen. Until release no
// replica starts leading. On SQLite it does nothing: the database file's
// own lock serves there.
func (s *Store) LockOut(ctx context.Context) (release func(), err error) {
	if !s.db.d.shared {
		return func() {}, nil
	}
	conn, err := s.lockOn(ctx, func(*sql.Conn) error { return nil })
	switch {
	case err != nil:
		return nil, fmt.Errorf("panel store: lock out the replicas: %w", err)
	case conn == nil:
		return nil, ErrReplicaRunning
	}
	return func() { dropConn(conn) }, nil
}
