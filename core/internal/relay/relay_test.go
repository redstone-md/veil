// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package relay_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/relay"
	"github.com/redstone-md/veil/core/internal/session"
)

type tc struct{ net.Conn }

func pair(t *testing.T) (*session.Session, *session.Session) {
	t.Helper()
	srvKP, _ := crypto.GenerateKeypair()
	cliKP, _ := crypto.GenerateKeypair()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	acc := make(chan net.Conn, 1)
	go func() { c, _ := ln.Accept(); acc <- c }()
	a, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b := <-acc
	type r struct {
		e   *session.Established
		err error
	}
	cc, sc := make(chan r, 1), make(chan r, 1)
	go func() { e, err := session.HandshakeAsInitiator(tc{a}, *cliKP, srvKP.Public, nil); cc <- r{e, err} }()
	go func() { e, err := session.HandshakeAsResponder(tc{b}, *srvKP, session.DenyPolicy{}); sc <- r{e, err} }()
	c, s := <-cc, <-sc
	if c.err != nil || s.err != nil {
		t.Fatal(c.err, s.err)
	}
	cli := session.New(session.NewSecureChannel(tc{a}, c.e), session.Options{Role: session.RoleClient})
	srv := session.New(session.NewSecureChannel(tc{b}, s.e), session.Options{Role: session.RoleServer})
	go func() { _ = cli.Run() }()
	go func() { _ = srv.Run() }()
	t.Cleanup(func() { _ = cli.Close(); _ = srv.Close() })
	return cli, srv
}

// TestPipeEchoAndHalfClose: client stream → server relay → TCP echo
// upstream and back, with byte counting and FIN propagation.
func TestPipeEchoAndHalfClose(t *testing.T) {
	cli, srv := pair(t)

	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.(*net.TCPConn).CloseWrite() }()
		}
	}()

	var up, down atomic.Int64
	go func() {
		st, err := srv.AcceptStream(context.Background())
		if err != nil {
			return
		}
		c, err := net.Dial("tcp", echo.Addr().String())
		if err != nil {
			return
		}
		defer c.Close()
		relay.Pipe(st, c,
			func(n int) bool { up.Add(int64(n)); return true },
			func(n int) bool { down.Add(int64(n)); return true })
	}()

	st, err := cli.OpenStream(context.Background(), frame.Address{Host: "echo", Port: 7})
	if err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, 2<<20)
	_, _ = rand.Read(payload)
	go func() { _, _ = st.Write(payload); _ = st.Close() }()
	got, err := io.ReadAll(st)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("echo mismatch: %d vs %d bytes", len(got), len(payload))
	}
	time.Sleep(50 * time.Millisecond)
	if up.Load() != int64(len(payload)) || down.Load() != int64(len(payload)) {
		t.Fatalf("counters up=%d down=%d want %d", up.Load(), down.Load(), len(payload))
	}
}

// TestPipeQuotaStops: a counter returning false ends the relay.
func TestPipeQuotaStops(t *testing.T) {
	cli, srv := pair(t)
	src, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	go func() {
		c, err := src.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 32*1024)
		for {
			if _, err := c.Write(buf); err != nil {
				return
			}
		}
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		st, _ := srv.AcceptStream(context.Background())
		c, err := net.Dial("tcp", src.Addr().String())
		if err != nil {
			return
		}
		var budget atomic.Int64
		budget.Store(1 << 20)
		relay.Pipe(st, c, func(n int) bool { return budget.Add(-int64(n)) > 0 }, nil)
	}()
	st, _ := cli.OpenStream(context.Background(), frame.Address{Host: "src", Port: 1})
	n, _ := io.Copy(io.Discard, st)
	if n > 2<<20 {
		t.Fatalf("quota not enforced: %d bytes", n)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("relay did not stop")
	}
}

// TestPipeEndsWhenTheClientAbandonsTheStream: a client that stops
// reading and sending mid-download (its app closed the connection)
// ends the node's relay and its upstream connection, instead of
// leaving them stalled on the client's full window until the session
// ends.
func TestPipeEndsWhenTheClientAbandonsTheStream(t *testing.T) {
	cli, srv := pair(t)
	src, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	upstreamGone := make(chan struct{})
	go func() {
		c, err := src.Accept()
		if err != nil {
			return
		}
		defer close(upstreamGone)
		defer c.Close()
		buf := make([]byte, 32*1024)
		for {
			if _, err := c.Write(buf); err != nil {
				return
			}
		}
	}()
	done := make(chan struct{})
	go func() {
		defer close(done)
		st, err := srv.AcceptStream(context.Background())
		if err != nil {
			return
		}
		c, err := net.Dial("tcp", src.Addr().String())
		if err != nil {
			return
		}
		defer c.Close()
		relay.Pipe(st, c, nil, nil)
	}()

	st, err := cli.OpenStream(context.Background(), frame.Address{Host: "src", Port: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(st, make([]byte, 64<<10)); err != nil {
		t.Fatal(err)
	}
	_ = st.CloseRead()
	_ = st.Close()
	for name, ch := range map[string]chan struct{}{"relay": done, "upstream connection": upstreamGone} {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("the node's %s outlived the abandoned stream", name)
		}
	}
}
