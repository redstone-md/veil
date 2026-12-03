// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package outbound

import (
	"context"
	"net"
	"net/netip"
	"testing"

	"github.com/redstone-md/veil/core/internal/route"
)

// sinkConn is a tunnel side that takes every write and nothing else.
type sinkConn struct{ net.Conn }

func (sinkConn) Write(p []byte) (int, error) { return len(p), nil }
func (sinkConn) Close() error                { return nil }

// BenchmarkTUNFlowSetup measures what opening a tunnelled TUN flow
// costs, up to its ClientHello reaching the tunnel: without name rules
// (the flow is dialed at once, as before sniffing existed) and with
// preset:ru (the hello is read for its SNI first).
func BenchmarkTUNFlowSetup(b *testing.B) {
	hello := clientHello(b, "example.com")
	dst := netip.MustParseAddrPort("203.0.113.5:443")
	tunnel := func(context.Context) (net.Conn, error) { return sinkConn{}, nil }
	for _, bc := range []struct {
		name           string
		domains, cidrs []string
	}{
		{"no name rules", nil, []string{"preset:ru"}},
		{"preset:ru", []string{"preset:ru"}, []string{"preset:ru"}},
	} {
		rules, err := route.New(bc.domains, bc.cidrs)
		if err != nil {
			b.Fatal(err)
		}
		r := New(rules, nil)
		b.Run(bc.name, func(b *testing.B) {
			for b.Loop() {
				c, err := r.DialTUN(b.Context(), dst, tunnel)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := c.Write(hello); err != nil {
					b.Fatal(err)
				}
				_ = c.Close()
			}
		})
	}
}
