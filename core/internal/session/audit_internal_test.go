// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

// Regression tests for the 2026-11 security review (docs/audit/).

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/bufpool"
	vcrypto "github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/frame"
)

// countingSink drains one end of a pipe and counts bytes.
func countingSink(c net.Conn) *atomic.Int64 {
	var n atomic.Int64
	go func() {
		buf := make([]byte, 64<<10)
		for {
			k, err := c.Read(buf)
			n.Add(int64(k))
			if err != nil {
				return
			}
		}
	}()
	return &n
}

func rawChannel(conn net.Conn, send, recv [32]byte, alg vcrypto.TransportCipher, rekey bool) *SecureChannel {
	c := &SecureChannel{
		conn:  &tconn{conn},
		send:  newAEADState(send, 0, alg),
		recv:  newAEADState(recv, 0, alg),
		alg:   alg,
		rekey: rekey,
	}
	c.wcond.L = &c.wmu
	return c
}

func testServer(t *testing.T, opts Options) (*Session, *atomic.Int64) {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	written := countingSink(b)
	opts.Role = RoleServer
	return New(rawChannel(a, [32]byte{1}, [32]byte{2}, vcrypto.CipherChaChaPoly, false), opts), written
}

func TestPingWithOversizedTokenIsIgnored(t *testing.T) {
	s, written := testServer(t, Options{})
	f := &frame.Frame{Type: frame.TypePing, Payload: make([]byte, 16000)}
	if _, err := s.dispatch(f, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if n := written.Load(); n != 0 {
		t.Fatalf("oversized PING was answered (%d bytes)", n)
	}
	f.Payload = make([]byte, 8)
	if _, err := s.dispatch(f, nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for written.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if written.Load() == 0 {
		t.Fatal("valid PING not answered")
	}
}

func TestControlBacklogIsBounded(t *testing.T) {
	a, b := net.Pipe() // b is never read: writes block forever
	defer a.Close()
	defer b.Close()
	c := rawChannel(a, [32]byte{1}, [32]byte{2}, vcrypto.CipherChaChaPoly, false)
	var err error
	for i := 0; i < 1_000_000 && err == nil; i++ {
		err = c.sendControl(frame.TypePong, 0, make([]byte, 8))
	}
	if err != errControlBacklog {
		t.Fatalf("control queue grew without bound (err=%v)", err)
	}
}

func TestUnsolicitedPongIgnored(t *testing.T) {
	s, _ := testServer(t, Options{})
	var p [8]byte
	p[0] = 0x7f // claims a ping sent long ago
	s.handlePong(&frame.Frame{Type: frame.TypePong, Payload: p[:]})
	if rtt := s.RTT(); rtt != 0 {
		t.Fatalf("unsolicited PONG changed RTT to %v", rtt)
	}
}

func openFrame(t *testing.T, id uint32, window uint32) *frame.Frame {
	t.Helper()
	p := frame.StreamOpenPayload{Target: frame.Address{Host: "example.com", Port: 80}, InitialWindow: window}
	b, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return &frame.Frame{Type: frame.TypeStreamOpen, StreamID: id, Payload: b}
}

func TestPeerStreamCap(t *testing.T) {
	s, _ := testServer(t, Options{MaxPeerStreams: 3})
	for i := uint32(0); i < 10; i++ {
		if _, err := s.dispatch(openFrame(t, 1+2*i, 1<<20), nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.NumStreams(); n != 3 {
		t.Fatalf("peer opened %d streams, cap is 3", n)
	}
	// A Reset frees the slot.
	st := s.lookup(1)
	st.Reset()
	if _, err := s.dispatch(openFrame(t, 99, 1<<20), nil); err != nil {
		t.Fatal(err)
	}
	if s.lookup(99) == nil {
		t.Fatal("slot not freed by Reset")
	}
}

func TestPeerOpenedWindowClamped(t *testing.T) {
	s, _ := testServer(t, Options{MaxStreamWindow: 16 << 20})
	if _, err := s.dispatch(openFrame(t, 1, 16<<20), nil); err != nil {
		t.Fatal(err)
	}
	if w := s.lookup(1).rxWindow; w > DefaultStreamRecvBuffer {
		t.Fatalf("peer-opened stream starts with a %d-byte window", w)
	}
}

func TestSessionBufferCap(t *testing.T) {
	s, _ := testServer(t, Options{MaxSessionBuffer: 100 << 10})
	for i := uint32(0); i < 4; i++ {
		if _, err := s.dispatch(openFrame(t, 1+2*i, DefaultStreamRecvBuffer), nil); err != nil {
			t.Fatal(err)
		}
	}
	chunk := make([]byte, 16<<10)
	for i := uint32(0); i < 4; i++ {
		for k := 0; k < 3; k++ { // 48 KiB per stream, within its window
			rec := bufpool.Get(len(chunk))
			copy(rec, chunk)
			if kept, _ := s.dispatch(&frame.Frame{Type: frame.TypeStreamData, StreamID: 1 + 2*i, Payload: rec}, rec); !kept {
				bufpool.Put(rec)
			}
		}
	}
	if b := s.buffered.Load(); b > 100<<10 {
		t.Fatalf("session buffers %d bytes, cap is %d", b, 100<<10)
	}
	// Reading drains the counter.
	st := s.lookup(1)
	buf := make([]byte, 64<<10)
	_ = st.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	for {
		if _, err := st.Read(buf); err != nil {
			break
		}
	}
	st.Reset()
	for _, id := range []uint32{3, 5, 7} {
		if st := s.lookup(id); st != nil {
			st.Reset()
		}
	}
	if b := s.buffered.Load(); b != 0 {
		t.Fatalf("buffered counter leaked: %d", b)
	}
}

func TestCreditClamped(t *testing.T) {
	s, _ := testServer(t, Options{})
	st := s.newStream(2, frame.Address{Host: "x", Port: 1}, frame.StreamTypeReliable, 1<<16, false)
	for i := 0; i < 10; i++ {
		st.addCredit(0xffffffff)
	}
	if st.txCredit > maxTxCredit {
		t.Fatalf("credit %d exceeds clamp", st.txCredit)
	}
}

func TestOutboundIDExhaustion(t *testing.T) {
	s, _ := testServer(t, Options{})
	s.nextOutbound.Store(1<<31 - 2)
	if _, err := s.allocateOutboundID(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.allocateOutboundID(); err != errStreamIDsExhausted {
		t.Fatalf("id wrapped instead of failing: %v", err)
	}
}

func TestRekeyRoundTrip(t *testing.T) {
	old := rekeyInterval
	rekeyInterval = 5
	defer func() { rekeyInterval = old }()
	for _, alg := range []vcrypto.TransportCipher{vcrypto.CipherChaChaPoly, vcrypto.CipherAES256GCM} {
		a, b := net.Pipe()
		k := [32]byte{7}
		tx := rawChannel(a, k, [32]byte{}, alg, true)
		rx := rawChannel(b, [32]byte{}, k, alg, true)
		const n = 40
		go func() {
			for i := 0; i < n; i++ {
				_ = tx.sendFrame(frame.TypeStreamData, 0, 1, []byte{byte(i)}, 0)
			}
		}()
		got, rekeys := 0, 0
		for got < n {
			buf, plain, err := rx.recvRecord()
			if err != nil {
				t.Fatalf("%v: record %d: %v", alg, got, err)
			}
			var f frame.Frame
			if _, err := frame.Parse(plain, &f); err != nil {
				t.Fatal(err)
			}
			switch f.Type {
			case frame.TypeControl:
				if f.Payload[0] != controlRekey {
					t.Fatal("unexpected control op")
				}
				if err := rx.rekeyRecv(); err != nil {
					t.Fatal(err)
				}
				rekeys++
			case frame.TypeStreamData:
				if f.Payload[0] != byte(got) {
					t.Fatalf("out of order: %d != %d", f.Payload[0], got)
				}
				got++
			}
			bufpool.Put(buf)
		}
		if rekeys < 5 {
			t.Fatalf("%v: only %d rekeys", alg, rekeys)
		}
		_ = a.Close()
		_ = b.Close()
	}
}

