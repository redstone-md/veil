package store

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
)

// Two replicas on one database: one leads at a time, and the other takes
// over once the leader stops.
func TestOneLeaderAtATime(t *testing.T) {
	dsn := pgtest.URL(t)
	if dsn == "" {
		t.Skip(pgtest.EnvURL + " not set")
	}
	oldRetry, oldCheck := leaderRetry, leaderCheck
	leaderRetry, leaderCheck = 20*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { leaderRetry, leaderCheck = oldRetry, oldCheck })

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
