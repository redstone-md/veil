// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport_test

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/redstone-md/veil/core/internal/transport"
)

// stubDialer answers after delay with err or a fresh stubConn. It
// records when it was started and whether ctx cancelled it. A deaf
// stub ignores ctx and always answers, like a dialer that finishes its
// handshake just as it is told to stop.
type stubDialer struct {
	delay time.Duration
	err   error
	deaf  bool

	startedAt atomic.Pointer[time.Time]
	cancelled atomic.Bool
	conn      atomic.Pointer[stubConn]
}

func (s *stubDialer) Dial(ctx context.Context, _ string) (transport.Conn, error) {
	now := time.Now()
	s.startedAt.Store(&now)
	t := time.NewTimer(s.delay)
	defer t.Stop()
	if !s.deaf {
		select {
		case <-t.C:
		case <-ctx.Done():
			s.cancelled.Store(true)
			return nil, ctx.Err()
		}
	} else {
		<-t.C
	}
	if s.err != nil {
		return nil, s.err
	}
	c := &stubConn{}
	s.conn.Store(c)
	return c, nil
}

type stubConn struct{ closed atomic.Bool }

func (c *stubConn) Read(p []byte) (int, error)  { return 0, io.EOF }
func (c *stubConn) Write(p []byte) (int, error) { return len(p), nil }
func (c *stubConn) Close() error                { c.closed.Store(true); return nil }
func (c *stubConn) LocalAddr() net.Addr         { return nil }
func (c *stubConn) RemoteAddr() net.Addr        { return nil }

// rtt is a healthy mobile round trip: Reality (TCP + TLS 1.3) needs
// two of them, QUIC one.
const rtt = 120 * time.Millisecond

func TestFallbackDialer_FirstListedWinsWithinAttemptDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reality := &stubDialer{delay: 2 * rtt}
		quic := &stubDialer{delay: rtt}
		d := transport.NewFallback(nil)
		d.Add("reality", "10.0.0.1:443", reality)
		d.Add("quic", "10.0.0.1:443", quic)

		start := time.Now()
		conn, won, err := d.Dial(t.Context())
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		if won.Label != "reality" {
			t.Errorf("winner = %q, want reality", won.Label)
		}
		if got := time.Since(start); got != 2*rtt {
			t.Errorf("dial took %v, want %v", got, 2*rtt)
		}
		if quic.startedAt.Load() != nil {
			t.Errorf("quic started although reality answered within the attempt delay")
		}
	})
}

func TestFallbackDialer_FailureStartsNextAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reality := &stubDialer{delay: 30 * time.Millisecond, err: errors.New("reset")}
		quic := &stubDialer{delay: rtt}
		d := transport.NewFallback(nil)
		d.Add("reality", "10.0.0.1:443", reality)
		d.Add("quic", "10.0.0.1:443", quic)

		start := time.Now()
		conn, won, err := d.Dial(t.Context())
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		if won.Label != "quic" {
			t.Errorf("winner = %q, want quic", won.Label)
		}
		if got := quic.startedAt.Load().Sub(start); got != 30*time.Millisecond {
			t.Errorf("quic started after %v, want 30ms (when reality failed)", got)
		}
	})
}

func TestFallbackDialer_HungFirstLetsNextWinAfterDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reality := &stubDialer{delay: time.Hour}
		quic := &stubDialer{delay: rtt}
		d := transport.NewFallback(nil)
		d.Add("reality", "10.0.0.1:443", reality)
		d.Add("quic", "10.0.0.1:443", quic)

		start := time.Now()
		conn, won, err := d.Dial(t.Context())
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		if won.Label != "quic" {
			t.Errorf("winner = %q, want quic", won.Label)
		}
		if got, want := time.Since(start), transport.AttemptDelay+rtt; got != want {
			t.Errorf("dial took %v, want %v", got, want)
		}
		synctest.Wait()
		if !reality.cancelled.Load() {
			t.Error("hung reality attempt was not cancelled")
		}
	})
}

func TestFallbackDialer_LateLoserIsClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Reality is slow but still first; QUIC starts after the
		// delay, ignores the cancel and hands back a conn anyway.
		reality := &stubDialer{delay: 300 * time.Millisecond}
		quic := &stubDialer{delay: rtt, deaf: true}
		d := transport.NewFallback(nil)
		d.Add("reality", "10.0.0.1:443", reality)
		d.Add("quic", "10.0.0.1:443", quic)

		conn, won, err := d.Dial(t.Context())
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()
		if won.Label != "reality" {
			t.Fatalf("winner = %q, want reality", won.Label)
		}
		time.Sleep(time.Second)
		late := quic.conn.Load()
		if late == nil || !late.closed.Load() {
			t.Error("connection that lost the race was not closed")
		}
		if reality.conn.Load().closed.Load() {
			t.Error("winning connection was closed")
		}
	})
}

func TestFallbackDialer_AllFailReturnsLastErrorWithoutWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := transport.NewFallback(nil)
		d.Add("reality", "x", &stubDialer{delay: 10 * time.Millisecond, err: errors.New("reality-fail")})
		d.Add("quic", "y", &stubDialer{delay: 10 * time.Millisecond, err: errors.New("quic-fail")})

		start := time.Now()
		_, _, err := d.Dial(t.Context())
		if err == nil || !strings.Contains(err.Error(), "quic-fail") {
			t.Fatalf("err = %v, want the last failure (quic-fail)", err)
		}
		if got := time.Since(start); got != 20*time.Millisecond {
			t.Errorf("gave up after %v, want 20ms", got)
		}
	})
}

// raceWith adds Reality, then QUIC, to a fresh dialer. QUIC answers
// first, as on a path that slows TCP down.
func raceWith(reality, quic *stubDialer) *transport.FallbackDialer {
	d := transport.NewFallback(nil)
	d.Add("reality", "10.0.0.1:443", reality)
	d.Add("quic", "10.0.0.1:18443", quic)
	return d
}

// A held-back backend that answers first still waits for the others to
// fail, however late that is.
func TestFallbackDialer_HeldBackStartsOnlyAfterTheOthersFail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reality := &stubDialer{delay: 4 * rtt}
		quic := &stubDialer{delay: rtt}
		d := raceWith(reality, quic)
		conn, won, err := d.Dial(t.Context())
		if err != nil || won.Label != "quic" {
			t.Fatalf("first dial: %v, winner %q, want quic", err, won.Label)
		}
		conn.Close()
		d.HoldBack(won)

		quic.startedAt.Store(nil)
		conn, won, err = d.Dial(t.Context())
		if err != nil || won.Label != "reality" {
			t.Fatalf("held-back dial: %v, winner %q, want reality", err, won.Label)
		}
		conn.Close()
		if quic.startedAt.Load() != nil {
			t.Error("held-back quic started while reality was still dialing")
		}

		reality.delay, reality.err = 5*time.Second, errors.New("timeout")
		start := time.Now()
		conn, won, err = d.Dial(t.Context())
		if err != nil || won.Label != "quic" {
			t.Fatalf("after reality fails: %v, winner %q, want quic", err, won.Label)
		}
		conn.Close()
		if got := quic.startedAt.Load().Sub(start); got != 5*time.Second {
			t.Errorf("held-back quic started after %v, want 5s (when reality failed)", got)
		}
	})
}

// With every backend held back the race is the usual one, and Release
// returns held-back backends to their places.
func TestFallbackDialer_AllHeldBackOrReleasedRaceAsUsual(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, release := range []bool{false, true} {
			reality := &stubDialer{delay: rtt}
			quic := &stubDialer{delay: time.Hour}
			d := raceWith(reality, quic)
			conn, won, err := d.Dial(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			conn.Close()
			d.HoldBack(won) // reality

			reality.delay, quic.delay = time.Hour, rtt
			conn, won, err = d.Dial(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			conn.Close()
			if release {
				d.Release()
			} else {
				d.HoldBack(won) // quic: now both are
			}

			start := time.Now()
			conn, won, err = d.Dial(t.Context())
			if err != nil {
				t.Fatalf("release %v: %v", release, err)
			}
			conn.Close()
			if want := transport.AttemptDelay + rtt; won.Label != "quic" || time.Since(start) != want {
				t.Errorf("release %v: %q won after %v, want quic after %v", release, won.Label, time.Since(start), want)
			}
		}
	})
}
