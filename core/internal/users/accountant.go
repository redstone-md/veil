// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package users

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

// Accountant maintains per-user usage and quota enforcement state for
// the lifetime of a single session. It satisfies the
// forward.Accountant interface but is defined here to avoid an
// import cycle.
type Accountant struct {
	store    *Store
	userID   string
	quotaCap int64 // 0 == unlimited
	used     int64 // accumulator within this session
	logger   *slog.Logger

	exceeded atomic.Bool

	// pending holds bytes not yet handed to the store accumulator.
	pending atomic.Int64
	// final is set by FlushFinal.
	final atomic.Bool

	// flushedAt records (unix nanos) when we last hit the store-side
	// accumulator. Atomic: Add runs concurrently from every stream.
	flushedAt atomic.Int64

	// flushEvery sets the minimum delay between flush calls so a
	// chatty session doesn't hammer SQLite.
	flushEvery time.Duration
}

// NewAccountant constructs a session-scoped accountant. user must
// be the User row at session start; later quota or usage changes take
// effect on the next session, not within an existing one (a joined node
// closes the sessions of a user the panel changes).
func NewAccountant(store *Store, user *User, logger *slog.Logger) *Accountant {
	if logger == nil {
		logger = slog.Default()
	}
	a := &Accountant{
		store:      store,
		userID:     user.ID,
		used:       user.UsedBytesCurrentMonth,
		logger:     logger,
		flushEvery: 10 * time.Second,
	}
	if user.QuotaBytesPerMonth != nil {
		a.quotaCap = *user.QuotaBytesPerMonth
	}
	if a.quotaCap > 0 && a.used >= a.quotaCap {
		a.exceeded.Store(true)
	}
	a.flushedAt.Store(time.Now().UnixNano())
	return a
}

// Add satisfies forward.Accountant.
func (a *Accountant) Add(direction string, n int) {
	if n <= 0 || a == nil {
		return
	}
	atomic.AddInt64(&a.used, int64(n))
	// Accumulate locally; the shared store map (one global mutex for
	// every user's every stream) is touched only on flush.
	a.pending.Add(int64(n))
	if a.final.Load() {
		// Session already flushed: late bytes from relays still
		// draining go straight to the store for the next flush.
		a.drain()
	}
	if a.quotaCap > 0 && atomic.LoadInt64(&a.used) >= a.quotaCap {
		a.markExceeded()
	}
	now := time.Now().UnixNano()
	if last := a.flushedAt.Load(); now-last > int64(a.flushEvery) && a.flushedAt.CompareAndSwap(last, now) {
		go a.flushOnce()
	}
}

// QuotaExceeded satisfies forward.Accountant.
func (a *Accountant) QuotaExceeded() bool {
	if a == nil {
		return false
	}
	return a.exceeded.Load()
}

func (a *Accountant) markExceeded() {
	if a.exceeded.Swap(true) {
		return
	}
	a.logger.Info("user quota exceeded; further forwarding rejected",
		"user_id", a.userID, "used", atomic.LoadInt64(&a.used), "quota", a.quotaCap)
	// A panel's replica takes its users' status from the panel alone, which
	// marks the user from the usage this node reports. A status written here
	// would never be sent back, and would outlive the monthly reset.
	if a.store.Replica() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.store.SetStatus(ctx, a.userID, StatusQuotaExceeded); err != nil {
			a.logger.Warn("failed to mark user quota_exceeded", "err", err)
		}
	}()
}

// drain hands locally pending bytes to the store accumulator.
func (a *Accountant) drain() {
	if n := a.pending.Swap(0); n > 0 {
		a.store.AccumulateBytes(a.userID, n)
	}
}

func (a *Accountant) flushOnce() {
	a.drain()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := a.store.FlushAccumulator(ctx); err != nil {
		a.logger.Warn("flush accumulator failed", "err", err)
	}
}

// FlushFinal forces a synchronous flush. Call once at session
// teardown so the last bytes are not lost.
func (a *Accountant) FlushFinal(ctx context.Context) {
	if a == nil {
		return
	}
	a.final.Store(true)
	a.drain()
	if _, err := a.store.FlushAccumulator(ctx); err != nil {
		a.logger.Warn("final flush accumulator failed", "err", err)
	}
}
