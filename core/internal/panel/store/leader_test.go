package store

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/pgdb"
	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
)

// Two replicas on one database: one leads at a time, and the other takes
// over once the leader stops.
func TestOneLeaderAtATime(t *testing.T) {
	dsn := pgtest.URL(t)
	if dsn == "" {
		t.Skip(pgtest.EnvURL + " not set")
	}
	shortenLeadership(t)

	var leading, most, leader atomic.Int32
	run := func(id int32) func(ctx context.Context) {
		return func(ctx context.Context) {
			n := leading.Add(1)
			leader.Store(id)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			<-ctx.Done()
			leading.Add(-1)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	stops := make([]context.CancelFunc, 2)
	for i := range stops {
		s, err := Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		ctx, cancel := context.WithCancel(context.Background())
		stops[i] = cancel
		done := make(chan struct{})
		t.Cleanup(func() { cancel(); <-done })
		go func() {
			defer close(done)
			s.Lead(ctx, log, run(int32(i)))
		}()
	}
	waitFor(t, func() bool { return leading.Load() == 1 })
	time.Sleep(100 * time.Millisecond) // the follower retries several times meanwhile
	first := leader.Load()
	stops[first]()
	waitFor(t, func() bool { return leader.Load() != first && leading.Load() == 1 })
	if most.Load() != 1 {
		t.Fatalf("%d replicas led at once, want 1", most.Load())
	}
}

// The leader lock is a panel's own: panels in two schemas of one database
// do not keep each other from leading, while within one schema LockOut
// keeps a second session out.
func TestLeaderLockIsPerSchema(t *testing.T) {
	if !pgtest.Enabled() {
		t.Skip(pgtest.EnvURL + " not set")
	}
	ctx := context.Background()
	dsn := pgtest.URL(t)
	var stores [2]*Store
	for i := range stores {
		s, err := Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		stores[i] = s
	}
	release, err := stores[0].LockOut(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if release, err := openStore(t).LockOut(ctx); err != nil {
		t.Errorf("a panel in another schema: %v", err)
	} else {
		release()
	}
	if _, err := stores[1].LockOut(ctx); !errors.Is(err, ErrReplicaRunning) {
		t.Errorf("a second session in the same schema: %v, want ErrReplicaRunning", err)
	}
}

// A tool opening a database a replica of an older build leads on is
// refused before it migrates the schema under that replica; once the
// replica stops, it opens the database at this build's schema.
func TestOpenLockedOutChecksTheLockFirst(t *testing.T) {
	if !pgtest.Enabled() {
		t.Skip(pgtest.EnvURL + " not set")
	}
	ctx := context.Background()
	dsn := pgtest.URL(t)
	raw, err := pgdb.Open(ctx, dsn, pgMigrations[:1])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	old := &Store{db: &sqlDB{raw: raw, d: postgresDialect}}
	release, err := old.LockOut(ctx)
	if err != nil {
		t.Fatal(err)
	}
	version := func() int {
		t.Helper()
		var v int
		if err := raw.QueryRowContext(ctx, `SELECT MAX(version) FROM migrations`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	if _, _, err := OpenLockedOut(ctx, dsn); !errors.Is(err, ErrReplicaRunning) {
		t.Fatalf("open under a leading replica = %v, want ErrReplicaRunning", err)
	}
	if v := version(); v != 1 {
		t.Fatalf("the refused open migrated the schema to v%d, want it left at v1", v)
	}
	release()
	s, unlock, err := OpenLockedOut(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	defer unlock()
	if v := version(); v != len(pgMigrations) {
		t.Errorf("schema at v%d, want v%d", v, len(pgMigrations))
	}
	if _, err := old.LockOut(ctx); !errors.Is(err, ErrReplicaRunning) {
		t.Errorf("a replica while the tool holds the database: %v, want ErrReplicaRunning", err)
	}
}

// A leader that stops answering without closing its connection, such as a
// host that vanished, loses the lock once the server's lease on its idle
// session runs out, and a follower takes over.
func TestStalledLeaderLosesTheLock(t *testing.T) {
	dsn := pgtest.URL(t)
	if dsn == "" {
		t.Skip(pgtest.EnvURL + " not set")
	}
	shortenLeadership(t)
	stores := make([]*Store, 2)
	for i := range stores {
		s, err := Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		stores[i] = s
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn, err := stores[0].lockLeader(ctx)
	if err != nil || conn == nil {
		t.Fatalf("first replica did not lead: %v", err)
	}
	defer conn.Close()
	// The first replica never pings its connection again.
	took := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		stores[1].Lead(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), func(ctx context.Context) {
			close(took)
			<-ctx.Done()
		})
	}()
	select {
	case <-took:
	case <-time.After(5 * time.Second):
		t.Fatal("the follower never took over from the stalled leader")
	}
	cancel()
	<-done
}

// A leader that keeps pinging holds its lock past many leases: the pings
// keep the server from ending its session as idle.
func TestLiveLeaderKeepsItsLease(t *testing.T) {
	dsn := pgtest.URL(t)
	if dsn == "" {
		t.Skip(pgtest.EnvURL + " not set")
	}
	shortenLeadership(t)
	s, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*leaderLease)
	defer cancel()
	runs := 0
	s.Lead(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), func(ctx context.Context) {
		runs++
		<-ctx.Done()
	})
	if runs != 1 {
		t.Errorf("led %d times in five leases, want once", runs)
	}
}

// fn returning on its own gives up leadership without claiming it was
// lost, and the replica leads again.
func TestLeaderWorkEndingIsNotLostLeadership(t *testing.T) {
	dsn := pgtest.URL(t)
	if dsn == "" {
		t.Skip(pgtest.EnvURL + " not set")
	}
	shortenLeadership(t)
	s, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var logs strings.Builder
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runs := 0
	s.Lead(ctx, slog.New(slog.NewTextHandler(&logs, nil)), func(context.Context) {
		if runs++; runs == 2 {
			cancel()
		}
	})
	if strings.Contains(logs.String(), "lost leadership") {
		t.Errorf("work that ended on its own was logged as lost leadership:\n%s", logs.String())
	}
}

// shortenLeadership makes elections fast for a test.
func shortenLeadership(t *testing.T) {
	oldRetry, oldCheck, oldLease := leaderRetry, leaderCheck, leaderLease
	leaderRetry, leaderCheck, leaderLease = 20*time.Millisecond, 20*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { leaderRetry, leaderCheck, leaderLease = oldRetry, oldCheck, oldLease })
}

// On SQLite the one panel always leads.
func TestSQLiteAlwaysLeads(t *testing.T) {
	if pgtest.Enabled() {
		t.Skip("SQLite only")
	}
	s := openStore(t)
	ran := false
	s.Lead(context.Background(), slog.Default(), func(context.Context) { ran = true })
	if !ran {
		t.Fatal("fn did not run")
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
