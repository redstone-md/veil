// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"context"
	"net"
	"net/netip"
	"testing"

	M "github.com/xjasonlyu/tun2socks/v2/metadata"

	"github.com/redstone-md/veil/core/internal/outbound"
	"github.com/redstone-md/veil/core/internal/route"
)

func TestUDPFlowToDirectNetworkGoesDirect(t *testing.T) {
	rules, err := route.New(nil, []string{"192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	dials := make(chan string, 1)
	peers := make(chan net.Conn, 1)
	router := outbound.New(rules, func(_ context.Context, network, address string) (net.Conn, error) {
		c, peer := net.Pipe()
		dials <- network + " " + address
		peers <- peer
		return c, nil
	})
	// No client: a direct flow must not need the session.
	d := &sessionDialer{router: func() *outbound.Router { return router }}
	m := &M.Metadata{
		Network: M.UDP,
		SrcIP:   netip.MustParseAddr("10.42.0.2"), SrcPort: 50000,
		DstIP: netip.MustParseAddr("192.0.2.9"), DstPort: 53,
	}

	pc, err := d.DialUDP(m)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if got := <-dials; got != "udp 192.0.2.9:53" {
		t.Fatalf("direct dial = %q", got)
	}
	peer := <-peers

	go func() { _, _ = pc.WriteTo([]byte("query"), m.UDPAddr()) }()
	buf := make([]byte, 16)
	n, err := peer.Read(buf)
	if err != nil || string(buf[:n]) != "query" {
		t.Fatalf("target read %q, %v", buf[:n], err)
	}

	go func() { _, _ = peer.Write([]byte("answer")) }()
	n, from, err := pc.ReadFrom(buf)
	if err != nil || string(buf[:n]) != "answer" {
		t.Fatalf("flow read %q, %v", buf[:n], err)
	}
	if from.String() != "192.0.2.9:53" {
		t.Fatalf("reply from %v, want the flow's destination", from)
	}
}
