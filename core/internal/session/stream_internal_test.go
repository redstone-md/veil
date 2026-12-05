// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/bufpool"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/frame"
)

func TestRxQueueZeroCopyAndCoalesce(t *testing.T) {
	var q rxQueue
	big := bufpool.Get(14 * 1024)
	for i := range big {
		big[i] = byte(i)
	}
	if !q.push(big, big) {
		t.Fatal("large payload should be queued zero-copy")
	}
	rec := bufpool.Get(16 * 1024)
	copy(rec, "hello")
	if q.push(rec, rec[:5]) {
		t.Fatal("small payload must be copied, not retained")
	}
	if q.push(nil, []byte(" world")) {
		t.Fatal("copy chunk expected")
	}
	if got := len(q.chunks) - q.head; got != 2 {
		t.Fatalf("small payloads should share one chunk: %d chunks", got)
	}
	out := make([]byte, q.size)
	if n := q.read(out); n != 14*1024+11 {
		t.Fatalf("read %d", n)
	}
	if !bytes.Equal(out[14*1024:], []byte("hello world")) || out[100] != 100 {
		t.Fatal("content mismatch")
	}
	if q.size != 0 || len(q.chunks) != 0 {
		t.Fatalf("queue not empty: size=%d chunks=%d", q.size, len(q.chunks))
	}
}

func TestRxQueueCompaction(t *testing.T) {
	var q rxQueue
	want := 0
	buf := make([]byte, 3)
	for i := 0; i < 1000; i++ {
		rec := bufpool.Get(8192)
		q.push(rec, rec[:5000]) // zero-copy, one chunk each
		want += 5000
		if i%2 == 1 {
			for j := 0; j < 5000/3+1 && q.size > 0; j++ {
				want -= q.read(buf)
			}
		}
	}
	if q.size != want {
		t.Fatalf("size=%d want %d", q.size, want)
	}
	if len(q.chunks)-q.head > 1000 || q.head > 64 && q.head*2 > len(q.chunks) {
		t.Fatalf("queue not compacting: head=%d len=%d", q.head, len(q.chunks))
	}
	q.release()
}

func newTestStream(rtt time.Duration, window uint32) *Stream {
	s := &Session{maxWindow: MaxStreamRecvBuffer, start: time.Now(), streams: map[uint32]*Stream{}}
	s.srtt.Store(int64(rtt))
	return s.newStream(1, frame.Address{Host: "x", Port: 1}, frame.StreamTypeReliable, window)
}

func TestWindowAutoTuneGrowsWhenWindowLimited(t *testing.T) {
	st := newTestStream(50*time.Millisecond, DefaultStreamRecvBuffer)
	st.rxEpoch = time.Now().Add(-10 * time.Millisecond) // half window in 10ms << 2*RTT
	emit := st.consumedLocked(DefaultStreamRecvBuffer / 2)
	if st.rxWindow != 2*DefaultStreamRecvBuffer {
		t.Fatalf("window = %d, want doubled", st.rxWindow)
	}
	if emit != DefaultStreamRecvBuffer/2+DefaultStreamRecvBuffer {
		t.Fatalf("emit = %d, want consumed + growth", emit)
	}
}

func TestWindowAutoTuneStaysForSlowConsumer(t *testing.T) {
	st := newTestStream(5*time.Millisecond, DefaultStreamRecvBuffer)
	st.rxEpoch = time.Now().Add(-time.Second) // slow drain
	if emit := st.consumedLocked(DefaultStreamRecvBuffer / 2); emit != DefaultStreamRecvBuffer/2 {
		t.Fatalf("emit = %d", emit)
	}
	if st.rxWindow != DefaultStreamRecvBuffer {
		t.Fatalf("slow consumer must not grow the window: %d", st.rxWindow)
	}
	// Below the quarter-window threshold: no update at all.
	if emit := st.consumedLocked(1000); emit != 0 {
		t.Fatalf("premature window update: %d", emit)
	}
	// Crossing it: one update for everything unreported.
	if emit := st.consumedLocked(DefaultStreamRecvBuffer / 4); emit != DefaultStreamRecvBuffer/4+1000 {
		t.Fatalf("quarter-window update = %d", emit)
	}
}

func TestWindowAutoTuneCapped(t *testing.T) {
	st := newTestStream(time.Second, MaxStreamRecvBuffer-1000)
	st.rxEpoch = time.Now()
	st.consumedLocked(int(st.rxWindow / 2))
	if st.rxWindow != MaxStreamRecvBuffer {
		t.Fatalf("window %d exceeds/undershoots cap", st.rxWindow)
	}
}

func TestHostileInitialWindowClamped(t *testing.T) {
	st := newTestStream(0, 1<<31)
	if st.rxWindow != MaxStreamRecvBuffer {
		t.Fatalf("rxWindow %d not clamped", st.rxWindow)
	}
}

// TestFlowControlViolationAbortsStream: a peer that sends past the
// granted window gets that stream aborted; the dispatcher (and every
// other stream) keeps running.
func TestFlowControlViolationAbortsStream(t *testing.T) {
	srvKP, _ := crypto.GenerateKeypair()
	cliKP, _ := crypto.GenerateKeypair()
	a, b := runPair(t,
		func(c *tconn) (*Established, error) { return HandshakeAsInitiator(c, *cliKP, srvKP.Public) },
		func(c *tconn) (*Established, error) { return HandshakeAsResponder(c, *srvKP, DenyPolicy{}) })
	cli := New(a, Options{Role: RoleClient, KeepAlive: -1})
	srv := New(b, Options{Role: RoleServer, KeepAlive: -1})
	go func() { _ = cli.Run() }()
	go func() { _ = srv.Run() }()
	defer cli.Close()
	defer srv.Close()

	const window = 32 * 1024
	bad, err := cli.OpenStreamFull(context.Background(), frame.Address{Host: "a", Port: 1}, frame.StreamTypeReliable, window)
	if err != nil {
		t.Fatal(err)
	}
	good, err := cli.OpenStream(context.Background(), frame.Address{Host: "b", Port: 2})
	if err != nil {
		t.Fatal(err)
	}
	srvBad, _ := srv.AcceptStream(context.Background())
	srvGood, _ := srv.AcceptStream(context.Background())

	// Bypass credit accounting: 3x the window, raw.
	if err := cli.secure.sendData(bad.ID(), make([]byte, 3*window), streamDataChunk); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4*window)
	var rerr error
	for rerr == nil {
		_, rerr = srvBad.Read(buf)
	}
	if !errors.Is(rerr, errFlowControl) {
		t.Fatalf("overrun stream read error = %v, want errFlowControl", rerr)
	}
	// The other stream is unaffected.
	go func() { _, _ = good.Write([]byte("still alive")) }()
	got := make([]byte, 11)
	if _, err := io.ReadFull(srvGood, got); err != nil || string(got) != "still alive" {
		t.Fatalf("healthy stream broken: %q %v", got, err)
	}
}

// TestEarlyFramesPadded inspects the raw frames a client stream emits:
// the first earlyPadFrames carry random padding (anti TLS-in-TLS),
// later ones are unpadded, and the payload is intact.
func TestEarlyFramesPadded(t *testing.T) {
	srvKP, _ := crypto.GenerateKeypair()
	cliKP, _ := crypto.GenerateKeypair()
	a, b := runPair(t,
		func(c *tconn) (*Established, error) { return HandshakeAsInitiator(c, *cliKP, srvKP.Public) },
		func(c *tconn) (*Established, error) { return HandshakeAsResponder(c, *srvKP, DenyPolicy{}) })
	cli := New(a, Options{Role: RoleClient, KeepAlive: -1})
	defer cli.Close()

	payload := make([]byte, 200*1024)
	for i := range payload {
		payload[i] = byte(i * 7)
	}
	// net.Pipe is synchronous: open + write from a goroutine while
	// this goroutine plays the (raw) server reader.
	go func() {
		st, err := cli.OpenStream(context.Background(), frame.Address{Host: "x", Port: 1})
		if err != nil {
			return
		}
		_, _ = st.Write(payload[:600])
		_, _ = st.Write(payload[600:])
	}()

	var got []byte
	var pads []int
	for len(got) < len(payload) {
		raw, err := b.RecvFrame()
		if err != nil {
			t.Fatal(err)
		}
		var f frame.Frame
		if _, err := frame.Parse(raw, &f); err != nil {
			t.Fatal(err)
		}
		if f.Type != frame.TypeStreamData {
			continue
		}
		got = append(got, f.Payload...)
		pads = append(pads, int(f.PaddingLen))
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("payload corrupted by early padding")
	}
	early := 0
	for _, p := range pads[:earlyPadFrames] {
		early += p
	}
	if early == 0 {
		t.Fatalf("first %d frames unpadded: %v", earlyPadFrames, pads[:earlyPadFrames])
	}
	for i, p := range pads[earlyPadFrames:] {
		if p != 0 {
			t.Fatalf("frame %d padded (%d) after the early budget", earlyPadFrames+i, p)
		}
	}
}

func TestHandshakeLengthsVary(t *testing.T) {
	seen := map[int]bool{}
	for i := 0; i < 8; i++ {
		seen[len(handshakePadding(padMsg1Min, padMsg1Max))] = true
	}
	if len(seen) < 2 {
		t.Fatal("handshake padding is not randomised")
	}
}

// budgetSession is a session whose streams' windows share budget,
// with an RTT that makes a quick drain ask for growth.
func budgetSession(budget uint32) *Session {
	s := &Session{maxWindow: MaxStreamRecvBuffer, recvBudget: int64(budget), start: time.Now(), streams: map[uint32]*Stream{}}
	s.srtt.Store(int64(50 * time.Millisecond))
	return s
}

// openTracked adds a stream to s as OpenStream would, with the window
// OpenStream would give it.
func openTracked(s *Session, id uint32) *Stream {
	st := s.newStream(id, frame.Address{Host: "x", Port: 1}, frame.StreamTypeReliable, s.openWindow())
	s.track(st)
	return st
}

// fastHalfWindow consumes half of st's window well inside two RTTs,
// which asks for the window to double.
func fastHalfWindow(st *Stream) {
	st.rxEpoch = time.Now().Add(-time.Millisecond)
	st.consumedLocked(int(st.rxWindow / 2))
}

// TestWindowGrowthSharesTheSessionBudget: every stream's window counts
// against the session's receive budget, windows grow only out of what
// it has left, and a stream that goes away hands its window back.
func TestWindowGrowthSharesTheSessionBudget(t *testing.T) {
	s := budgetSession(3 * DefaultStreamRecvBuffer)
	a, b := openTracked(s, 1), openTracked(s, 3)

	fastHalfWindow(a)
	if a.rxWindow != 2*DefaultStreamRecvBuffer {
		t.Fatalf("first stream window = %d, want it doubled out of the budget", a.rxWindow)
	}
	fastHalfWindow(b)
	if b.rxWindow != DefaultStreamRecvBuffer {
		t.Fatalf("second stream window = %d, want no growth with the budget spent", b.rxWindow)
	}

	s.removeStream(1)
	fastHalfWindow(a) // a reader draining what the removed stream still holds
	if a.rxWindow != 2*DefaultStreamRecvBuffer {
		t.Fatalf("removed stream window = %d, want no growth after removal", a.rxWindow)
	}
	fastHalfWindow(b)
	if b.rxWindow != 2*DefaultStreamRecvBuffer {
		t.Fatalf("second stream window = %d, want growth once the first gave its window back", b.rxWindow)
	}
}

// TestStreamsOpenSmallerWhenTheBudgetRunsShort: once the open streams
// hold the budget, a new stream starts with a small window instead of
// adding the full default past the budget.
func TestStreamsOpenSmallerWhenTheBudgetRunsShort(t *testing.T) {
	s := budgetSession(2*DefaultStreamRecvBuffer + minOpenWindow/2)
	for id := uint32(1); id <= 3; id += 2 {
		if st := openTracked(s, id); st.rxWindow != DefaultStreamRecvBuffer {
			t.Fatalf("stream %d window = %d, want the default while the budget lasts", id, st.rxWindow)
		}
	}
	if st := openTracked(s, 5); st.rxWindow != minOpenWindow {
		t.Fatalf("window with the budget spent = %d, want %d", st.rxWindow, minOpenWindow)
	}
	if got := (&Session{}).openWindow(); got != DefaultStreamRecvBuffer {
		t.Fatalf("window with no budget = %d, want the default", got)
	}
}
