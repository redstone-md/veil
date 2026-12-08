// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/frame"
)

// blackholeAfter forwards src→dst until limit bytes have passed, then
// silently swallows everything (no RST, no FIN) — the TSPU "16-20 KB"
// behaviour.
func blackholeAfter(dst, src net.Conn, limit int) {
	buf := make([]byte, 4096)
	passed := 0
	for {
		n, err := src.Read(buf)
		if n > 0 && passed < limit {
			m := min(n, limit-passed)
			_, _ = dst.Write(buf[:m])
			passed += m
		}
		if err != nil {
			return
		}
	}
}

func TestStallDetectedQuickly(t *testing.T) {

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	// client <-> proxy <-> server; server→client direction dies after 16 KiB.
	proxyLn, _ := net.Listen("tcp", "127.0.0.1:0")
	defer proxyLn.Close()
	go func() {
		c, err := proxyLn.Accept()
		if err != nil {
			return
		}
		u, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			return
		}
		go func() { _, _ = io.Copy(u, c) }()
		blackholeAfter(c, u, 16*1024)
	}()

	srvKP, _ := crypto.GenerateKeypair()
	cliKP, _ := crypto.GenerateKeypair()
	srvDone := make(chan *Session, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		est, err := HandshakeAsResponder(&tconn{c}, *srvKP, DenyPolicy{})
		if err != nil {
			return
		}
		srv := New(NewSecureChannel(&tconn{c}, est), Options{Role: RoleServer, StallTimeout: 300 * time.Millisecond})
		go func() { _ = srv.Run() }()
		srvDone <- srv
		st, err := srv.AcceptStream(context.Background())
		if err != nil {
			return
		}
		_, _ = st.Write(make([]byte, 1<<20)) // download that will hit the block
	}()

	c, err := net.Dial("tcp", proxyLn.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	est, err := HandshakeAsInitiator(&tconn{c}, *cliKP, srvKP.Public, nil)
	if err != nil {
		t.Fatal(err)
	}
	cli := New(NewSecureChannel(&tconn{c}, est), Options{Role: RoleClient, StallTimeout: 300 * time.Millisecond})
	runErr := make(chan error, 1)
	go func() { runErr <- cli.Run() }()
	srv := <-srvDone
	defer srv.Close()

	st, err := cli.OpenStream(context.Background(), frame.Address{Host: "x", Port: 1})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, st) }()

	t0 := time.Now()
	select {
	case <-cli.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("stalled session not detected")
	}
	if !errors.Is(cli.closeErr, ErrStalled) {
		t.Fatalf("close cause = %v, want ErrStalled", cli.closeErr)
	}
	if got := cli.BytesReceived(); got > 32*1024 {
		t.Fatalf("received %d bytes before the block?", got)
	}
	t.Logf("stall detected after %s, %d bytes received", time.Since(t0).Round(time.Millisecond), cli.BytesReceived())
}
