// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package serve

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
)

// directWorld is one exit behind a counting proxy, and a client of it
// started from a client.yaml carrying a routing block. Every direct
// dial the client makes lands on echo (TCP) or udpEcho (UDP) and is
// recorded.
type directWorld struct {
	socks   string
	echo    string
	udpEcho string
	link    *countingProxy

	mu     sync.Mutex
	dialed []string
}

// newDirectWorld starts the exit with exitExtra appended to its YAML
// and the client with routing appended to its own.
func newDirectWorld(t *testing.T, ctx context.Context, exitExtra, routing string) *directWorld {
	t.Helper()
	dir := t.TempDir()
	userKeyPath, user := writeKey(t, dir, "user.key")
	exitAddr, exitKP := startExit(t, ctx, dir, "exit", realityTarget(t), exitExtra, user.Public)
	w := &directWorld{
		socks:   freePort(t),
		echo:    echoServer(t, "127.0.0.1:0"),
		udpEcho: udpEchoServer(t, 0),
		link:    startCountingProxy(t, exitAddr),
	}
	cfgPath := writeFile(t, filepath.Join(dir, "client.yaml"), fmt.Sprintf(`servers:
  - type: reality
    addr: %q
    sni: "example.com"
server_static_key_b64: %q
static_key_path: %q
socks5_listen: %q
%s`, w.link.addr, crypto.EncodePublicKey(exitKP.Public), userKeyPath, w.socks, routing))
	cfg, err := config.LoadClient(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	w.start(ctx, cfg)
	return w
}

// start runs a client of cfg whose direct dials go through w.dial.
func (w *directWorld) start(ctx context.Context, cfg *config.ClientConfig) {
	c := client.New(cfg, nil, nil)
	c.SetDirectDialer(w.dial)
	go func() { _ = c.Run(ctx) }()
}

// dial records addr and connects to the echo server of network instead.
func (w *directWorld) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	w.mu.Lock()
	w.dialed = append(w.dialed, addr)
	w.mu.Unlock()
	to := w.echo
	if network == "udp" {
		to = w.udpEcho
	}
	var d net.Dialer
	return d.DialContext(ctx, network, to)
}

func (w *directWorld) directDials() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.dialed...)
}

// viaTunnel downloads 1 MiB from target and reports whether it crossed
// the client→exit link.
func (w *directWorld) viaTunnel(t *testing.T, target string) bool {
	t.Helper()
	return w.overLink(t, "download from "+target, 1<<20, func() error {
		return downloadThrough(w.socks, target, 1<<20)
	})
}

// udpViaTunnel echoes 32 KiB of datagrams off target through the
// association a and reports whether they crossed the client→exit link.
func (w *directWorld) udpViaTunnel(t *testing.T, a *socksUDP, target string) bool {
	t.Helper()
	const datagrams, size = 32, 1024
	return w.overLink(t, "udp echo from "+target, 2*datagrams*size, func() error {
		payload := make([]byte, size)
		for range datagrams {
			if err := a.echo(target, payload); err != nil {
				return err
			}
		}
		return nil
	})
}

// overLink runs move, which carries n bytes between the client and a
// target, and reports whether they crossed the client→exit link.
func (w *directWorld) overLink(t *testing.T, what string, n int64, move func() error) bool {
	t.Helper()
	before := w.link.bytes.Load()
	if err := move(); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	time.Sleep(200 * time.Millisecond)
	moved := w.link.bytes.Load() - before
	switch {
	case moved >= n:
		return true
	case moved <= n/8:
		return false
	}
	t.Fatalf("%s moved %d bytes over the exit link: neither tunnelled nor direct", what, moved)
	return false
}

// udpEchoServer echoes every datagram back to its sender, delay later.
func udpEchoServer(t *testing.T, delay time.Duration) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 64*1024)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			reply := append([]byte(nil), buf[:n]...)
			time.AfterFunc(delay, func() { _, _ = pc.WriteTo(reply, from) })
		}
	}()
	return pc.LocalAddr().String()
}

// TestClientDirectByDomain: a target matching direct_domains is dialed
// by the client itself and never reaches the exit; other targets still
// ride the tunnel.
func TestClientDirectByDomain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newDirectWorld(t, ctx, "", `routing:
  direct_domains: ["test.ru"]
`)
	waitUntil(t, "tunnel echo", 20*time.Second, func() error {
		return echoThrough(w.socks, w.echo, []byte("via exit"))
	})

	if !w.viaTunnel(t, w.echo) {
		t.Fatal("an unmatched IP target bypassed the tunnel")
	}
	if w.viaTunnel(t, "test.ru:80") {
		t.Fatal("test.ru crossed the exit link despite the direct_domains rule")
	}
	if w.viaTunnel(t, "www.test.ru:443") {
		t.Fatal("a subdomain of test.ru crossed the exit link")
	}
	if got := w.directDials(); len(got) != 2 || got[0] != "test.ru:80" || got[1] != "www.test.ru:443" {
		t.Fatalf("direct dials = %v, want [test.ru:80 www.test.ru:443]", got)
	}
}

// TestClientDirectByNetwork: an IP target inside direct_cidrs goes
// direct; a domain target is matched by name only, so localhost still
// rides the tunnel even though it resolves into the network.
func TestClientDirectByNetwork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newDirectWorld(t, ctx, "", `routing:
  direct_cidrs: ["127.0.0.0/8"]
`)
	_, port, _ := net.SplitHostPort(w.echo)
	byName := net.JoinHostPort("localhost", port)
	waitUntil(t, "tunnel echo", 20*time.Second, func() error {
		return echoThrough(w.socks, byName, []byte("via exit"))
	})

	if !w.viaTunnel(t, byName) {
		t.Fatal("a domain target was routed by where it resolves")
	}
	if w.viaTunnel(t, w.echo) {
		t.Fatal("an IP target inside direct_cidrs crossed the exit link")
	}
	if got := w.directDials(); len(got) != 1 || got[0] != w.echo {
		t.Fatalf("direct dials = %v, want [%s]", got, w.echo)
	}
}

// TestClientDirectUDP: one SOCKS5 UDP association talks to a target
// matching direct_domains straight from the client, and to every other
// target through the exit.
func TestClientDirectUDP(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newDirectWorld(t, ctx, "", `routing:
  direct_domains: ["test.ru"]
`)
	_, port, _ := net.SplitHostPort(w.udpEcho)
	direct := net.JoinHostPort("udp.test.ru", port)
	waitUntil(t, "tunnel echo", 20*time.Second, func() error {
		return echoThrough(w.socks, w.echo, []byte("via exit"))
	})
	a := associateUDP(t, w.socks)

	if !w.udpViaTunnel(t, a, w.udpEcho) {
		t.Fatal("an unmatched UDP target bypassed the tunnel")
	}
	if w.udpViaTunnel(t, a, direct) {
		t.Fatal("udp.test.ru crossed the exit link despite the direct_domains rule")
	}
	if !w.udpViaTunnel(t, a, w.udpEcho) {
		t.Fatal("the tunnelled UDP flow left the tunnel once the association also went direct")
	}

	// A late reply still names its own destination after the
	// association has sent elsewhere.
	slow := udpEchoServer(t, 300*time.Millisecond)
	if err := a.send(slow, []byte("late")); err != nil {
		t.Fatal(err)
	}
	if err := a.echo(direct, []byte("meanwhile")); err != nil {
		t.Fatal(err)
	}
	if err := a.expect(slow, []byte("late")); err != nil {
		t.Fatalf("late reply from %s: %v", slow, err)
	}
	if got := w.directDials(); len(got) != 1 || got[0] != direct {
		t.Fatalf("direct dials = %v, want [%s]", got, direct)
	}
}

// TestClientRejectsBadRouting: a broken rule fails the client config,
// naming the culprit.
func TestClientRejectsBadRouting(t *testing.T) {
	for _, tc := range []struct{ block, want string }{
		{"routing:\n  direct_domains: [\"preset:mars\"]\n", `"mars"`},
		{"routing:\n  direct_cidrs: [\"10.0.0.0/33\"]\n", `"10.0.0.0/33"`},
	} {
		path := writeFile(t, filepath.Join(t.TempDir(), "client.yaml"), `servers:
  - { type: quic, addr: "127.0.0.1:1" }
server_static_key_b64: "AAAA"
static_key_path: "client.key"
`+tc.block)
		_, err := config.LoadClient(path)
		if err == nil || !strings.Contains(err.Error(), "routing") || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("LoadClient with %q: err = %v, want it to name routing and %s", tc.block, err, tc.want)
		}
	}
}
