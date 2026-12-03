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
// dial the client makes lands on echo and is recorded.
type directWorld struct {
	socks string
	echo  string
	link  *countingProxy

	mu     sync.Mutex
	dialed []string
}

func newDirectWorld(t *testing.T, ctx context.Context, routing string) *directWorld {
	t.Helper()
	dir := t.TempDir()
	userKeyPath, user := writeKey(t, dir, "user.key")
	exitAddr, exitKP := startExit(t, ctx, dir, "exit", realityTarget(t), user.Public)
	w := &directWorld{
		socks: freePort(t),
		echo:  echoServer(t, "127.0.0.1:0"),
		link:  startCountingProxy(t, exitAddr),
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
	c := client.New(cfg, nil, nil)
	c.SetDirectDialer(func(ctx context.Context, network, addr string) (net.Conn, error) {
		w.mu.Lock()
		w.dialed = append(w.dialed, addr)
		w.mu.Unlock()
		var d net.Dialer
		return d.DialContext(ctx, network, w.echo)
	})
	go func() { _ = c.Run(ctx) }()
	return w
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
	before := w.link.bytes.Load()
	if err := downloadThrough(w.socks, target, 1<<20); err != nil {
		t.Fatalf("download from %s: %v", target, err)
	}
	time.Sleep(200 * time.Millisecond)
	moved := w.link.bytes.Load() - before
	switch {
	case moved >= 1<<20:
		return true
	case moved <= 128*1024:
		return false
	}
	t.Fatalf("download from %s moved %d bytes over the exit link: neither tunnelled nor direct", target, moved)
	return false
}

// TestClientDirectByDomain: a target matching direct_domains is dialed
// by the client itself and never reaches the exit; other targets still
// ride the tunnel.
func TestClientDirectByDomain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newDirectWorld(t, ctx, `routing:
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
	w := newDirectWorld(t, ctx, `routing:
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
