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
// Once a winner is picked it is held for the lifetime of the session:
// no mid-flight transport switching, since that would interrupt
// long-lived flows (game sessions, video calls) for marginal latency
// wins. If every backend errors, the last error is wrapped and
// returned.
type FallbackDialer struct {
	logger  *slog.Logger
	options []dialerOption
}

type dialerOption struct {
	label  string
	addr   string
	dialer Dialer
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

// dialResult carries the outcome of one dial attempt.
type dialResult struct {
	conn  Conn
	label string
	addr  string
	err   error
}

// Dial runs the staggered race described on FallbackDialer and
// returns the winning connection and its backend label. Losing
// attempts are cancelled via the shared context; any connection they
// produce after the race is closed by the drain goroutine.
func (f *FallbackDialer) Dial(ctx context.Context) (Conn, string, error) {
	if len(f.options) == 0 {
		return nil, "", errors.New("transport: no backends configured")
	}

	raceCtx, cancel := context.WithCancel(ctx)
	defer cancel() // stops the attempts still running once Dial returns
	results := make(chan dialResult, len(f.options))

	stagger := time.NewTimer(AttemptDelay)
	defer stagger.Stop()
	started, pending := 0, 0
	// startNext launches the next backend and restarts the delay
	// that the one after it waits for.
	startNext := func() {
		opt := f.options[started]
		started++
		pending++
		stagger.Reset(AttemptDelay)
		f.logger.Info("transport dial", "transport", opt.label, "addr", opt.addr)
		go func() {
			conn, err := opt.dialer.Dial(raceCtx, opt.addr)
			results <- dialResult{conn: conn, label: opt.label, addr: opt.addr, err: err}
		}()
	}
	startNext()

	var lastErr error
	for {
		// A nil channel never fires: with nothing left to start, only
		// results and ctx matter.
		var next <-chan time.Time
		if started < len(f.options) {
			next = stagger.C
		}
		select {
		case <-next:
			startNext()
		case r := <-results:
			pending--
			if r.err == nil {
				f.logger.Info("transport race won", "transport", r.label, "addr", r.addr)
				go drainAndClose(results, pending)
				return r.conn, r.label, nil
			}
			f.logger.Warn("transport dial failed",
				"transport", r.label, "addr", r.addr, "err", r.err)
			lastErr = r.err
			if ctx.Err() != nil {
				continue // the ctx case returns; start nothing new
			}
			if started < len(f.options) {
				startNext()
			} else if pending == 0 {
				return nil, "", fmt.Errorf("all transports failed: %w", lastErr)
			}
		case <-ctx.Done():
			go drainAndClose(results, pending)
			return nil, "", ctx.Err()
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
