// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

	M "github.com/xjasonlyu/tun2socks/v2/metadata"

	"github.com/redstone-md/veil/core/internal/outbound"
	"github.com/redstone-md/veil/core/internal/route"
)

// fakeProtector stands in for VpnService.protect: it records the fds
// it is handed and answers with ok.
type fakeProtector struct {
	ok  bool
	fds chan uintptr
}

func newFakeProtector(ok bool) *fakeProtector {
	return &fakeProtector{ok: ok, fds: make(chan uintptr, 4)}
}

func (p *fakeProtector) protect(fd uintptr) bool {
	p.fds <- fd
	return p.ok
}

// fdPipeDialer is the dialer an Android FD pipe installs, routing by
// the direct network 127.0.0.0/8 through a protected direct dial.
func fdPipeDialer(t *testing.T, p *fakeProtector) *sessionDialer {
	t.Helper()
	rules, err := route.New(nil, []string{"127.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	router := outbound.New(rules, ProtectedDial(p.protect))
	return &sessionDialer{router: func() *outbound.Router { return router }}
}

func TestDirectTCPFlowIsProtectedBeforeItConnects(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	p := newFakeProtector(true)
	d := fdPipeDialer(t, p)
	dst := netip.MustParseAddrPort(ln.Addr().String())

	conn, err := d.DialContext(context.Background(), &M.Metadata{
		Network: M.TCP,
		SrcIP:   netip.MustParseAddr("10.42.0.2"), SrcPort: 50000,
		DstIP: dst.Addr(), DstPort: dst.Port(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	select {
	case <-p.fds:
	default:
		t.Fatal("direct flow dialed without protect")
	}
	peer, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if _, err := conn.Write([]byte("hi")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2)
	if _, err := peer.Read(buf); err != nil || string(buf) != "hi" {
		t.Fatalf("target read %q, %v", buf, err)
	}
}

func TestDirectUDPFlowIsProtected(t *testing.T) {
	target, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	p := newFakeProtector(true)
	d := fdPipeDialer(t, p)
	dst := netip.MustParseAddrPort(target.LocalAddr().String())
	m := &M.Metadata{
		Network: M.UDP,
		SrcIP:   netip.MustParseAddr("10.42.0.2"), SrcPort: 50000,
		DstIP: dst.Addr(), DstPort: dst.Port(),
	}

	pc, err := d.DialUDP(m)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	select {
	case <-p.fds:
	default:
		t.Fatal("direct flow dialed without protect")
	}
	if _, err := pc.WriteTo([]byte("query"), m.UDPAddr()); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	n, _, err := target.ReadFrom(buf)
	if err != nil || string(buf[:n]) != "query" {
		t.Fatalf("target read %q, %v", buf[:n], err)
	}
}

func TestSocketTheVPNRefusesToProtectNeverConnects(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan struct{})
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.Close()
			close(accepted)
		}
	}()

	_, err = ProtectedDial(newFakeProtector(false).protect)(context.Background(), "tcp", ln.Addr().String())
	if !errors.Is(err, outbound.ErrNoBypass) {
		t.Fatalf("dial error %v, want ErrNoBypass", err)
	}
	ln.Close() // ends Accept if nothing connected
	select {
	case <-accepted:
		t.Fatal("refused socket reached the target")
	default:
	}
}
