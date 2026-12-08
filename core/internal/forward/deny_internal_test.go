// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package forward

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/route"
	"github.com/redstone-md/veil/core/internal/session"
)

type testConn struct{ net.Conn }

// serve runs a forwarding server with opts on one session and returns
// the client end. Names resolve through hosts instead of DNS.
func serve(t *testing.T, opts Options, hosts map[string][]netip.Addr) *session.Session {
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
	type result struct {
		est *session.Established
		err error
	}
	cc, sc := make(chan result, 1), make(chan result, 1)
	go func() {
		e, err := session.HandshakeAsInitiator(testConn{a}, *cliKP, srvKP.Public, nil)
		cc <- result{e, err}
	}()
	go func() {
		e, err := session.HandshakeAsResponder(testConn{b}, *srvKP, session.DenyPolicy{})
		sc <- result{e, err}
	}()
	c, s := <-cc, <-sc
	if c.err != nil || s.err != nil {
		t.Fatal(c.err, s.err)
	}
	cli := session.New(session.NewSecureChannel(testConn{a}, c.est), session.Options{Role: session.RoleClient})
	srv := session.New(session.NewSecureChannel(testConn{b}, s.est), session.Options{Role: session.RoleServer})
	ctx, cancel := context.WithCancel(context.Background())
	fwd := NewServer(srv, opts)
	fwd.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if addrs, ok := hosts[host]; ok {
			return addrs, nil
		}
		return nil, errors.New("no such host")
	}
	go func() { _ = cli.Run() }()
	go func() { _ = srv.Run() }()
	go func() { _ = fwd.Run(ctx) }()
	t.Cleanup(func() { cancel(); _ = cli.Close(); _ = srv.Close() })
	return cli
}

// tcpEcho sends a payload to target through a stream of cli and
// returns what comes back.
func tcpEcho(cli *session.Session, target frame.Address) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := cli.OpenStream(ctx, target)
	if err != nil {
		return "", err
	}
	defer st.Close()
	_ = st.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := st.Write([]byte("ping")); err != nil {
		return "", err
	}
	got := make([]byte, 4)
	n, err := io.ReadFull(st, got)
	return string(got[:n]), err
}

// udpEcho sends a datagram to target through a Datagram stream of cli
// and returns the reply.
func udpEcho(cli *session.Session, target frame.Address) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := cli.OpenStreamWithType(ctx, target, frame.StreamTypeDatagram)
	if err != nil {
		return "", err
	}
	defer st.Close()
	_ = st.SetDeadline(time.Now().Add(2 * time.Second))
	if err := session.WriteDatagram(st, []byte("ping")); err != nil {
		return "", err
	}
	buf := make([]byte, session.MaxDatagramSize)
	n, err := session.ReadDatagram(st, buf)
	return string(buf[:n]), err
}

// echoes starts a TCP and a UDP echo server on addr and returns their
// ports.
func echoes(t *testing.T, addr string) (tcpPort, udpPort uint16) {
	t.Helper()
	ln, err := net.Listen("tcp", addr+":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	pc, err := net.ListenPacket("udp", addr+":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(buf[:n], from)
		}
	}()
	return uint16(ln.Addr().(*net.TCPAddr).Port), uint16(pc.LocalAddr().(*net.UDPAddr).Port)
}

// TestNameWithADeniedAddressIsRefusedWhole: a name that resolves to a
// denied address and to an allowed one is refused, over TCP and UDP,
// although the allowed address serves the port; a name resolving only
// to allowed addresses is served.
func TestNameWithADeniedAddressIsRefusedWhole(t *testing.T) {
	// The denied address is never dialled, so it needs no listener; the
	// allowed one is 127.0.0.1 because macOS has no other loopback
	// address up by default.
	deny, err := route.New(nil, []string{"192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	denied, allowed := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("127.0.0.1")
	tcpPort, udpPort := echoes(t, allowed.String())
	cli := serve(t, Options{AllowPrivateTargets: true, Deny: deny}, map[string][]netip.Addr{
		"mixed.test": {denied, allowed},
		"clean.test": {allowed},
	})

	if got, err := tcpEcho(cli, frame.Address{Host: "clean.test", Port: tcpPort}); got != "ping" {
		t.Fatalf("tcp to an allowed name: got %q, %v", got, err)
	}
	if got, err := udpEcho(cli, frame.Address{Host: "clean.test", Port: udpPort}); got != "ping" {
		t.Fatalf("udp to an allowed name: got %q, %v", got, err)
	}
	if got, err := tcpEcho(cli, frame.Address{Host: "mixed.test", Port: tcpPort}); err == nil || got != "" {
		t.Fatalf("tcp to a name with a denied address reached the allowed one: got %q", got)
	}
	if got, err := udpEcho(cli, frame.Address{Host: "mixed.test", Port: udpPort}); err == nil || got != "" {
		t.Fatalf("udp to a name with a denied address reached the allowed one: got %q", got)
	}
}
