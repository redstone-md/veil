// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

import (
	"io"
	"net"
	"runtime"
	"testing"
)

// wrapped hides a conn behind NetConn, as tls.Conn does.
type wrapped struct{ inner net.Conn }

func (w wrapped) NetConn() net.Conn { return w.inner }

// TestTCPPathStatsReadsTheSocketUnderAWrapper: the stats come from the
// TCP socket a TLS-like conn exposes through NetConn, where the OS has
// the query.
func TestTCPPathStatsReadsTheSocketUnderAWrapper(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	payload := make([]byte, 64<<10)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write(payload)
	}()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := io.ReadFull(c, make([]byte, len(payload))); err != nil {
		t.Fatal(err)
	}

	var outer net.Conn = struct {
		net.Conn
		wrapped
	}{wrapped: wrapped{inner: c}}
	stats, ok := TCPPathStats(outer)
	switch runtime.GOOS {
	case "linux", "android", "darwin", "ios":
		if !ok {
			t.Fatal("no stats for a TCP socket")
		}
		if stats.RecvBytes < uint64(len(payload)) {
			t.Fatalf("RecvBytes = %d, want at least %d", stats.RecvBytes, len(payload))
		}
	default:
		if ok {
			t.Fatalf("stats on %s, which has no query: %+v", runtime.GOOS, stats)
		}
	}
}
