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

// readBehind queues queued bytes on st, then reads and consumes n of
// them quickly, as a reader that has fallen behind the peer would.
func readBehind(st *Stream, queued, n int) uint32 {
	st.deliver(nil, make([]byte, queued), false)
	st.rxEpoch = time.Now().Add(-time.Millisecond)
	st.rxq.read(make([]byte, n))
	return st.consumedLocked(n)
}

// TestWindowShrinksWhileTheReaderIsBehind: a reader that drained half
// a window without ever catching up holds the credit back, however
// fast it read, so the queue stops growing past what it can take.
func TestWindowShrinksWhileTheReaderIsBehind(t *testing.T) {
	st := newTestStream(50*time.Millisecond, DefaultStreamRecvBuffer)
	if emit := readBehind(st, DefaultStreamRecvBuffer, DefaultStreamRecvBuffer/2); emit != 0 {
		t.Fatalf("emit = %d, want the consumed credit withheld", emit)
	}
	if st.rxWindow != DefaultStreamRecvBuffer/2 {
		t.Fatalf("window = %d, want halved", st.rxWindow)
	}
	if uint32(st.rxq.size) > st.rxWindow {
		t.Fatalf("queue %d past the window %d: a compliant peer would be aborted", st.rxq.size, st.rxWindow)
	}
}

// TestWindowHoldsWithAPartialBacklog: a reader neither caught up nor
// far behind keeps its window as it is.
func TestWindowHoldsWithAPartialBacklog(t *testing.T) {
	st := newTestStream(50*time.Millisecond, DefaultStreamRecvBuffer)
	emit := readBehind(st, DefaultStreamRecvBuffer*3/4, DefaultStreamRecvBuffer/2)
	if st.rxWindow != DefaultStreamRecvBuffer || emit != DefaultStreamRecvBuffer/2 {
		t.Fatalf("window = %d, emit = %d; want both unchanged", st.rxWindow, emit)
	}
}

// TestShrunkWindowsGiveGrowthBackAndRegrowFree: shrinking returns
// growth to the session's budget, and growing back up to the initial
// window takes none of it.
func TestShrunkWindowsGiveGrowthBackAndRegrowFree(t *testing.T) {
	s := &Session{maxWindow: MaxStreamRecvBuffer, recvBudget: DefaultStreamRecvBuffer, start: time.Now(), streams: map[uint32]*Stream{}}
	s.srtt.Store(int64(50 * time.Millisecond))
	open := func(id uint32) *Stream {
		st := s.newStream(id, frame.Address{Host: "x", Port: 1}, frame.StreamTypeReliable, DefaultStreamRecvBuffer)
		s.streams[id] = st
		return st
	}

	grown := open(1)
	grown.rxEpoch = time.Now().Add(-time.Millisecond)
	grown.consumedLocked(DefaultStreamRecvBuffer / 2)
	if grown.rxWindow != 2*DefaultStreamRecvBuffer || s.rxGrown.Load() != DefaultStreamRecvBuffer {
		t.Fatalf("window = %d, budget held = %d; want it doubled out of the budget", grown.rxWindow, s.rxGrown.Load())
	}
	readBehind(grown, 2*DefaultStreamRecvBuffer, DefaultStreamRecvBuffer)
	if grown.rxWindow != DefaultStreamRecvBuffer || s.rxGrown.Load() != 0 {
		t.Fatalf("window = %d, budget held = %d; want it halved and the growth given back", grown.rxWindow, s.rxGrown.Load())
	}

	shrunk := open(3)
	readBehind(shrunk, DefaultStreamRecvBuffer, DefaultStreamRecvBuffer/2)
	shrunk.rxq.read(make([]byte, DefaultStreamRecvBuffer/2)) // the reader catches up
	shrunk.rxEpoch = time.Now().Add(-time.Millisecond)
	shrunk.consumedLocked(DefaultStreamRecvBuffer / 2)
	if shrunk.rxWindow != DefaultStreamRecvBuffer || s.rxGrown.Load() != 0 {
		t.Fatalf("window = %d, budget held = %d; want it back at the initial size for free", shrunk.rxWindow, s.rxGrown.Load())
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
		func(c *tconn) (*Established, error) { return HandshakeAsInitiator(c, *cliKP, srvKP.Public, nil) },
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
		func(c *tconn) (*Established, error) { return HandshakeAsInitiator(c, *cliKP, srvKP.Public, nil) },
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

// TestWindowGrowthSharesTheSessionBudget: streams grow their windows
// only out of what the session's receive budget has left, and a stream
// that goes away hands its growth back.
func TestWindowGrowthSharesTheSessionBudget(t *testing.T) {
	s := &Session{maxWindow: MaxStreamRecvBuffer, recvBudget: DefaultStreamRecvBuffer, start: time.Now(), streams: map[uint32]*Stream{}}
	s.srtt.Store(int64(50 * time.Millisecond))
	open := func(id uint32) *Stream {
		st := s.newStream(id, frame.Address{Host: "x", Port: 1}, frame.StreamTypeReliable, DefaultStreamRecvBuffer)
		s.streams[id] = st
		return st
	}
	// fastHalfWindow consumes half a window well inside two RTTs, which
	// asks for the window to double.
	fastHalfWindow := func(st *Stream) {
		st.rxEpoch = time.Now().Add(-time.Millisecond)
		st.consumedLocked(int(st.rxWindow / 2))
	}

	a, b := open(1), open(3)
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
		t.Fatalf("second stream window = %d, want growth once the first gave its share back", b.rxWindow)
	}
}
