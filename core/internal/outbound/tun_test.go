// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package outbound

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/route"
)

// endpoint stands in for one way out (the protected direct dial or the
// tunnel): it records each dial and hands the test the far end of the
// connection, where the flow's bytes arrive.
type endpoint struct {
	dials chan string
	peers chan net.Conn
}

func newEndpoint() *endpoint {
	return &endpoint{dials: make(chan string, 4), peers: make(chan net.Conn, 4)}
}

func (e *endpoint) dial(_ context.Context, network, address string) (net.Conn, error) {
	c, peer := net.Pipe()
	e.dials <- network + " " + address
	e.peers <- peer
	return c, nil
}

// tunnel adapts the endpoint to the tunnel side of DialTUN.
func (e *endpoint) tunnel(dst netip.AddrPort) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) { return e.dial(ctx, "tcp", dst.String()) }
}

// expectDial returns the dial the endpoint saw within wait, or fails.
// A zero wait means the dial must already have happened.
func (e *endpoint) expectDial(t *testing.T, wait time.Duration) (string, net.Conn) {
	t.Helper()
	select {
	case d := <-e.dials:
		return d, <-e.peers
	default:
	}
	if wait == 0 {
		t.Fatal("no dial yet")
	}
	select {
	case d := <-e.dials:
		return d, <-e.peers
	case <-time.After(wait):
		t.Fatalf("no dial within %v", wait)
		return "", nil
	}
}

func (e *endpoint) expectNoDial(t *testing.T) {
	t.Helper()
	select {
	case d := <-e.dials:
		t.Fatalf("unexpected dial %q", d)
	default:
	}
}

// testRouter sends the name test.ru and the network 192.0.2.0/24
// direct through the returned direct endpoint.
func testRouter(t *testing.T) (*Router, *endpoint) {
	t.Helper()
	rules, err := route.New([]string{"test.ru"}, []string{"192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	direct := newEndpoint()
	return New(rules, direct.dial), direct
}

func TestTUNFlowToDirectNetworkDialsDirectAtOnce(t *testing.T) {
	r, direct := testRouter(t)
	tunnel := newEndpoint()
	dst := netip.MustParseAddrPort("192.0.2.7:443")

	c, err := r.DialTUN(t.Context(), dst, tunnel.tunnel(dst))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	// No first bytes were written: the address alone decided.
	if d, _ := direct.expectDial(t, 0); d != "tcp 192.0.2.7:443" {
		t.Fatalf("direct dial = %q", d)
	}
	tunnel.expectNoDial(t)
}

func TestTUNFlowTakesTheTunnelWhenTheDirectSocketCannotBypassTheVPN(t *testing.T) {
	rules, err := route.New(nil, []string{"192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	r := New(rules, func(context.Context, string, string) (net.Conn, error) {
		return nil, fmt.Errorf("protect refused: %w", ErrNoBypass)
	})
	tunnel := newEndpoint()
	dst := netip.MustParseAddrPort("192.0.2.7:443")

	c, err := r.DialTUN(t.Context(), dst, tunnel.tunnel(dst))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if d, _ := tunnel.expectDial(t, 0); d != "tcp 192.0.2.7:443" {
		t.Fatalf("tunnel dial = %q", d)
	}
}

// clientHello returns the first TLS record crypto/tls sends to name:
// a real ClientHello, post-quantum key share included, so it is larger
// than one TUN segment.
func clientHello(t testing.TB, name string) []byte {
	t.Helper()
	c, s := net.Pipe()
	defer s.Close()
	go func() { _ = tls.Client(c, &tls.Config{ServerName: name}).Handshake() }()
	defer c.Close()
	hdr := make([]byte, 5)
	if _, err := io.ReadFull(s, hdr); err != nil {
		t.Fatal(err)
	}
	body := make([]byte, binary.BigEndian.Uint16(hdr[3:]))
	if _, err := io.ReadFull(s, body); err != nil {
		t.Fatal(err)
	}
	return append(hdr, body...)
}

// sendFirstBytes writes payload into the flow in chunks of at most
// chunk bytes, the way a TUN hands over a hello larger than one
// segment, and returns once the target has read it all. Complete first
// bytes decide the route at once, so the dial may not wait for the
// sniff timeout.
func sendFirstBytes(t *testing.T, flow net.Conn, payload []byte, chunk int, target *endpoint) (string, []byte) {
	t.Helper()
	wrote := make(chan error, 1)
	go func() {
		for rest := payload; len(rest) > 0; {
			n := min(chunk, len(rest))
			if _, err := flow.Write(rest[:n]); err != nil {
				wrote <- err
				return
			}
			rest = rest[n:]
		}
		wrote <- nil
	}()
	dial, peer := target.expectDial(t, sniffTimeout/2)
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(peer, got); err != nil {
		t.Fatal(err)
	}
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	return dial, got
}

func TestTUNFlowRoutesByFirstBytes(t *testing.T) {
	dst := netip.MustParseAddrPort("203.0.113.5:443")
	cases := []struct {
		name    string
		payload []byte
		direct  bool
	}{
		{"TLS to a direct name", clientHello(t, "test.ru"), true},
		{"TLS to another name", clientHello(t, "example.com"), false},
		{"HTTP/1 to a direct host", []byte("GET / HTTP/1.1\r\nHost: test.ru\r\nAccept: */*\r\n\r\n"), true},
		{"HTTP/1 to another host", []byte("GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"), false},
		{"another protocol", []byte("SSH-2.0-OpenSSH_9.9\r\n"), false},
		{"broken TLS record", []byte{0x16, 0x03, 0x01, 0x00, 0x04, 0x02, 0x00, 0x00, 0x00}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, direct := testRouter(t)
			tunnel := newEndpoint()
			flow, err := r.DialTUN(t.Context(), dst, tunnel.tunnel(dst))
			if err != nil {
				t.Fatal(err)
			}
			defer flow.Close()

			want, other := tunnel, direct
			if tc.direct {
				want, other = direct, tunnel
			}
			dial, got := sendFirstBytes(t, flow, tc.payload, 700, want)
			if dial != "tcp 203.0.113.5:443" {
				t.Fatalf("dial = %q", dial)
			}
			if !bytes.Equal(got, tc.payload) {
				t.Fatal("first bytes changed on the way to the target")
			}
			other.expectNoDial(t)
		})
	}
}

func TestTUNFlowWithSilentClientTakesTheTunnelAfterTimeout(t *testing.T) {
	r, direct := testRouter(t)
	tunnel := newEndpoint()
	dst := netip.MustParseAddrPort("203.0.113.5:443")
	flow, err := r.DialTUN(t.Context(), dst, tunnel.tunnel(dst))
	if err != nil {
		t.Fatal(err)
	}
	defer flow.Close()

	// A client on a web port that waits for the server's greeting is
	// routed by address once the sniff timeout passes.
	start := time.Now()
	_, server := tunnel.expectDial(t, 5*time.Second)
	if waited := time.Since(start); waited < sniffTimeout*9/10 {
		t.Fatalf("routed after %v, before the sniff timeout", waited)
	}
	const greeting = "J\x00\x00\x00\x0a8.4.0\x00"
	go func() { _, _ = server.Write([]byte(greeting)) }()
	got := make([]byte, len(greeting))
	if _, err := io.ReadFull(flow, got); err != nil {
		t.Fatal(err)
	}
	if string(got) != greeting {
		t.Fatalf("greeting = %q", got)
	}
	direct.expectNoDial(t)
}

// TestTUNFlowOffWebPortsSkipsTheWait: only web ports carry a TLS SNI
// or HTTP Host worth waiting for, so a flow to any other port is routed
// by address at once, whether its client or its server speaks first.
func TestTUNFlowOffWebPortsSkipsTheWait(t *testing.T) {
	for _, port := range []uint16{22, 25, 3306, 9000} {
		t.Run(fmt.Sprint(port), func(t *testing.T) {
			r, direct := testRouter(t)
			tunnel := newEndpoint()
			dst := netip.AddrPortFrom(netip.MustParseAddr("203.0.113.5"), port)
			flow, err := r.DialTUN(t.Context(), dst, tunnel.tunnel(dst))
			if err != nil {
				t.Fatal(err)
			}
			defer flow.Close()

			_, server := tunnel.expectDial(t, 0)
			const greeting = "220 ready\r\n"
			go func() { _, _ = server.Write([]byte(greeting)) }()
			got := make([]byte, len(greeting))
			if _, err := io.ReadFull(flow, got); err != nil {
				t.Fatal(err)
			}
			if string(got) != greeting {
				t.Fatalf("greeting = %q", got)
			}
			direct.expectNoDial(t)
		})
	}
}

// TestTUNFlowSniffsForServerRequiredDomains: with no local rules, the
// domains a server requires direct still get the first-bytes check, so
// a name under them on a foreign address goes direct.
func TestTUNFlowSniffsForServerRequiredDomains(t *testing.T) {
	direct, tunnel := newEndpoint(), newEndpoint()
	r := New(nil, direct.dial)
	required, err := route.New([]string{"preset:ru"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.SetRequired(required)
	dst := netip.MustParseAddrPort("203.0.113.5:443")
	flow, err := r.DialTUN(t.Context(), dst, tunnel.tunnel(dst))
	if err != nil {
		t.Fatal(err)
	}
	defer flow.Close()

	if dial, _ := sendFirstBytes(t, flow, clientHello(t, "bank.ru"), 700, direct); dial != "tcp 203.0.113.5:443" {
		t.Fatalf("direct dial = %q", dial)
	}
	tunnel.expectNoDial(t)
}
