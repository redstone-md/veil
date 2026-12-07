// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"
)

// FanInListener accepts from N underlying listeners and exposes a
// single Accept channel. It is the server-side glue that lets one
// session-handling code path serve every configured transport.
type FanInListener struct {
	logger *slog.Logger

	mu        sync.Mutex
	listeners []Listener
	closed    chan struct{}
	once      sync.Once

	accepted chan acceptResult
}

type acceptResult struct {
	conn Conn
	from string
	err  error
}

// NewFanIn returns an empty fan-in listener. Add backends with Add.
func NewFanIn(logger *slog.Logger) *FanInListener {
	if logger == nil {
		logger = slog.Default()
	}
	return &FanInListener{
		logger:   logger,
		closed:   make(chan struct{}),
		accepted: make(chan acceptResult, 32),
	}
}

// Add starts a goroutine that pulls from ln until ln returns an error
// (typically because Close was called) and forwards every connection
// to the fan-in channel. The label is used for logging only.
func (f *FanInListener) Add(label string, ln Listener) {
	f.mu.Lock()
	f.listeners = append(f.listeners, ln)
	f.mu.Unlock()

	go func() {
		backoff := 5 * time.Millisecond
		for {
			conn, err := ln.Accept(context.Background())
			if err != nil {
				select {
				case <-f.closed:
					return
				default:
				}
				if errors.Is(err, net.ErrClosed) {
					select {
					case f.accepted <- acceptResult{err: err, from: label}:
					case <-f.closed:
					}
					return
				}
				// Transient (EMFILE, a peer aborting mid-accept, ...):
				// keep serving, like net/http does, with a capped
				// backoff so a hot error loop can't spin a core.
				f.logger.Warn("transport accept error; retrying",
					"transport", label, "err", err, "backoff", backoff)
				select {
				case <-time.After(backoff):
				case <-f.closed:
					return
				}
				backoff = min(backoff*2, time.Second)
				continue
			}
			backoff = 5 * time.Millisecond
			select {
			case f.accepted <- acceptResult{conn: conn, from: label}:
			case <-f.closed:
				_ = conn.Close()
				return
			}
		}
	}()
}

// Accept returns the next connection from any backend listener, or
// an error if ctx is cancelled or the fan-in is closed.
func (f *FanInListener) Accept(ctx context.Context) (Conn, error) {
	for {
		select {
		case r := <-f.accepted:
			if r.err != nil {
				// Per-backend errors are logged but not surfaced
				// unless every backend has died, which we detect
				// by the closed signal.
				f.logger.Warn("transport listener stopped",
					"transport", r.from, "err", r.err)
				continue
			}
			return r.conn, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-f.closed:
			return nil, errors.New("transport: fan-in closed")
		}
	}
}

// Close shuts down every backend listener.
func (f *FanInListener) Close() error {
	var first error
	f.once.Do(func() {
		close(f.closed)
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, ln := range f.listeners {
			if err := ln.Close(); err != nil && first == nil {
				first = err
			}
		}
	})
	return first
}

// AttemptDelay is how long FallbackDialer.Dial gives a started backend
// before it starts the next one: the "Connection Attempt Delay" of
// Happy Eyeballs (RFC 8305 section 5), which recommends 250 ms.
//
// A later backend still has to finish its own handshake, so the first
// one wins as long as its handshake is shorter than AttemptDelay plus
// the later one's. Reality (TCP, then TLS 1.3: 2 RTT) against QUIC
// (1 RTT) therefore keeps winning up to an RTT of about AttemptDelay,
// which covers mobile and cross-border paths (50-150 ms) with room for
// jitter. A longer delay would only slow the switch away from a
// blocked transport that hangs instead of failing.
const AttemptDelay = 250 * time.Millisecond

// FallbackDialer tries its backends Happy Eyeballs style, in the order
// they were added, which is the order of the config's servers list
// (and of a share link). The first backend starts at once; each next
// one starts AttemptDelay after the previous, or at once when an
// attempt fails. The first to finish its handshake wins
// and the rest are cancelled and torn down. So the first-listed
// transport carries the session whenever it is healthy, and a blocked
// one costs only AttemptDelay.
//
// A backend that connects but then carries nothing (a censor that lets
// the handshake through and drops the rest) would win every race and
// fail every time. The caller holds such a backend back with HoldBack:
// it then starts only once every other backend has failed, until
// Release. When every backend is held back, none is.
//
// Once a winner is picked it is held for the lifetime of the session:
// no mid-flight transport switching, since that would interrupt
// long-lived flows (game sessions, video calls) for marginal latency
// wins. If every backend errors, the last error is wrapped and
// returned.
type FallbackDialer struct {
	logger  *slog.Logger
	options []dialerOption

	mu   sync.Mutex
	held map[int]bool // option index -> held back
}

type dialerOption struct {
	label  string
	addr   string
	dialer Dialer
}

// Backend names the backend that won a Dial: its transport label and
// address, and which of the added backends it is, for HoldBack.
type Backend struct {
	Label string
	Addr  string
	index int
}

// NewFallback constructs an empty fall-back dialer.
func NewFallback(logger *slog.Logger) *FallbackDialer {
	if logger == nil {
		logger = slog.Default()
	}
	return &FallbackDialer{logger: logger}
}

// Add registers a backend. Backends are tried in the order they are
// added, so add the preferred transport first.
func (f *FallbackDialer) Add(label, addr string, d Dialer) {
	f.options = append(f.options, dialerOption{label: label, addr: addr, dialer: d})
}

// HoldBack makes later Dials start b only after every other backend
// has failed.
func (f *FallbackDialer) HoldBack(b Backend) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.held == nil {
		f.held = make(map[int]bool)
	}
	f.held[b.index] = true
	f.logger.Info("transport held back", "transport", b.Label, "addr", b.Addr)
}

// Release returns every held-back backend to its place in the order.
func (f *FallbackDialer) Release() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.held)
}

// order is the sequence one Dial tries: the backends not held back, in
// the order added, then the held-back ones. ready counts the first
// group. With every backend held back, none is.
func (f *FallbackDialer) order() (order []int, ready int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.held) >= len(f.options) {
		clear(f.held)
	}
	var later []int
	for i := range f.options {
		if f.held[i] {
			later = append(later, i)
		} else {
			order = append(order, i)
		}
	}
	return append(order, later...), len(order)
}

// dialResult carries the outcome of one dial attempt.
type dialResult struct {
	conn    Conn
	backend Backend
	err     error
}

// Dial runs the staggered race described on FallbackDialer and
// returns the winning connection and its backend. Losing attempts are
// cancelled via the shared context; any connection they produce after
// the race is closed by the drain goroutine.
func (f *FallbackDialer) Dial(ctx context.Context) (Conn, Backend, error) {
	if len(f.options) == 0 {
		return nil, Backend{}, errors.New("transport: no backends configured")
	}

	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel() // stops the attempts still running once Dial returns
	results := make(chan dialResult, len(f.options))

	order, ready := f.order()
	stagger := time.NewTimer(AttemptDelay)
	defer stagger.Stop()
	started, pending := 0, 0
	// startNext launches the next backend and restarts the delay
	// that the one after it waits for.
	startNext := func() {
		i := order[started]
		opt := f.options[i]
		started++
		pending++
		stagger.Reset(AttemptDelay)
		f.logger.Info("transport dial", "transport", opt.label, "addr", opt.addr)
		b := Backend{Label: opt.label, Addr: opt.addr, index: i}
		go func() {
			conn, err := opt.dialer.Dial(raceCtx, opt.addr)
			results <- dialResult{conn: conn, backend: b, err: err}
		}()
	}
	// mayStart reports whether the next backend may start now: a
	// held-back one waits until every attempt before it has failed.
	mayStart := func() bool {
		return started < len(order) && (started != ready || pending == 0)
	}
	startNext()

	var lastErr error
	for {
		// A nil channel never fires: with nothing that may start, only
		// results and ctx matter.
		var next <-chan time.Time
		if mayStart() {
			next = stagger.C
		}
		select {
		case <-next:
			startNext()
		case r := <-results:
			pending--
			if r.err == nil {
				f.logger.Info("transport race won", "transport", r.backend.Label, "addr", r.backend.Addr)
				go drainAndClose(results, pending)
				return r.conn, r.backend, nil
			}
			f.logger.Warn("transport dial failed",
				"transport", r.backend.Label, "addr", r.backend.Addr, "err", r.err)
			lastErr = r.err
			if ctx.Err() != nil {
				continue // the ctx case returns; start nothing new
			}
			if mayStart() {
				startNext()
			} else if pending == 0 {
				return nil, Backend{}, fmt.Errorf("all transports failed: %w", lastErr)
			}
		case <-ctx.Done():
			go drainAndClose(results, pending)
			return nil, Backend{}, ctx.Err()
		}
	}
}

// drainAndClose receives the remaining race results and closes any
// connection that arrives after the race is already settled.
func drainAndClose(ch <-chan dialResult, expected int) {
	for range expected {
		r := <-ch
		if r.conn != nil {
			_ = r.conn.Close()
		}
	}
}
