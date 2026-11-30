// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/frame"
)

func TestStreamReadDeadline(t *testing.T) {
	t.Parallel()
	cli, srv, cleanup := newPairedSessions(t)
	defer cleanup()
	go func() { _ = srv.Run() }()
	go func() { _ = cli.Run() }()

	st, err := cli.OpenStream(context.Background(), frame.Address{Host: "x", Port: 1})
	if err != nil {
		t.Fatal(err)
	}
	_ = st.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	t0 := time.Now()
	_, err = st.Read(make([]byte, 10))
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
	if d := time.Since(t0); d < 40*time.Millisecond || d > 2*time.Second {
		t.Fatalf("deadline fired after %s", d)
	}
	// Clearing the deadline makes the stream usable again.
	_ = st.SetReadDeadline(time.Time{})
	srvSt, err := srv.AcceptStream(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = srvSt.Write([]byte("ok")) }()
	buf := make([]byte, 2)
	if _, err := io.ReadFull(st, buf); err != nil || string(buf) != "ok" {
		t.Fatalf("read after clearing deadline: %q %v", buf, err)
	}
}

func TestSessionMeasuresRTT(t *testing.T) {
	t.Parallel()
	cli, srv, cleanup := newPairedSessions(t)
	defer cleanup()
	go func() { _ = srv.Run() }()
	go func() { _ = cli.Run() }()
	deadline := time.Now().Add(3 * time.Second)
	for cli.RTT() == 0 || srv.RTT() == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("no RTT sample: cli=%s srv=%s", cli.RTT(), srv.RTT())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestCopyToAndReadFrom exercises the zero-copy WriterTo / ReaderFrom
// paths end to end, including vectored writes of several chunks.
func TestCopyToAndReadFrom(t *testing.T) {
	t.Parallel()
	cli, srv, cleanup := newPairedSessions(t)
	defer cleanup()
	go func() { _ = srv.Run() }()
	go func() { _ = cli.Run() }()

	payload := make([]byte, 3<<20+12345)
	_, _ = rand.Read(payload)
	st, err := cli.OpenStream(context.Background(), frame.Address{Host: "x", Port: 1})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan []byte, 1)
	go func() {
		s, err := srv.AcceptStream(context.Background())
		if err != nil {
			done <- nil
			return
		}
		var got bytes.Buffer
		_, _ = s.WriteTo(&got)
		done <- got.Bytes()
	}()
	if _, err := st.ReadFrom(bytes.NewReader(payload)); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	select {
	case got := <-done:
		if !bytes.Equal(got, payload) {
			t.Fatalf("payload mismatch: %d vs %d bytes", len(got), len(payload))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("transfer stalled")
	}
}

// TestSessionCloseAbortsReaders: a session dying must surface as an
// error (not a clean EOF) to stream readers, so relays tear down both
// directions.
func TestSessionCloseAbortsReaders(t *testing.T) {
	t.Parallel()
	cli, srv, cleanup := newPairedSessions(t)
	defer cleanup()
	go func() { _ = srv.Run() }()
	go func() { _ = cli.Run() }()
	st, err := cli.OpenStream(context.Background(), frame.Address{Host: "x", Port: 1})
	if err != nil {
		t.Fatal(err)
	}
	errc := make(chan error, 1)
	go func() { _, err := st.Read(make([]byte, 1)); errc <- err }()
	time.Sleep(20 * time.Millisecond)
	_ = cli.Close()
	select {
	case err := <-errc:
		if err == nil || errors.Is(err, io.EOF) {
			t.Fatalf("reader got %v, want an abort error", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reader not woken by session close")
	}
}

// TestTinyWindowDoesNotStall: a peer-advertised window below the
// 2 KiB silly-window floor must still let data through.
func TestTinyWindowDoesNotStall(t *testing.T) {
	t.Parallel()
	cli, srv, cleanup := newPairedSessions(t)
	defer cleanup()
	go func() { _ = srv.Run() }()
	go func() { _ = cli.Run() }()
	st, err := cli.OpenStreamFull(context.Background(), frame.Address{Host: "x", Port: 1}, frame.StreamTypeReliable, 1024)
	if err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, 64*1024)
	_, _ = rand.Read(payload)
	done := make(chan []byte, 1)
	go func() {
		s, _ := srv.AcceptStream(context.Background())
		got, _ := io.ReadAll(s)
		done <- got
	}()
	go func() { _, _ = st.Write(payload); _ = st.Close() }()
	select {
	case got := <-done:
		if !bytes.Equal(got, payload) {
			t.Fatalf("mismatch: %d bytes", len(got))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("tiny-window transfer stalled")
	}
}
