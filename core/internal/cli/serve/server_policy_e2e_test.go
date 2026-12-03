// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package serve

import (
	"context"
	"net"
	"slices"
	"testing"
	"time"
)

// TestClientDirectByServerPolicy: a client with no routing rules of its
// own dials what its exit's presets deny itself, by domain and by
// network, so the exit never sees those flows. The exit's own entries
// steer nothing: those targets ride the tunnel and the exit refuses
// them. Everything else still rides the tunnel.
func TestClientDirectByServerPolicy(t *testing.T) {
	t.Run("domain", func(t *testing.T) {
		logs := captureLogs(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		w := newDirectWorld(t, ctx, "deny_domains: [\"preset:ru\", \"evil.test\"]\n", "")
		_, port, _ := net.SplitHostPort(w.echo)
		waitUntil(t, "tunnel echo", 20*time.Second, func() error {
			return echoThrough(w.socks, w.echo, []byte("via exit"))
		})

		if !w.viaTunnel(t, w.echo) {
			t.Fatal("an unmatched IP target bypassed the tunnel")
		}
		if w.viaTunnel(t, "test.ru:80") {
			t.Fatal("test.ru crossed the exit link though the exit's preset denies it")
		}
		if _, err := logs.denial("test.ru:80"); err == nil {
			t.Fatal("the exit saw and denied a flow the client should have sent direct")
		}
		custom := net.JoinHostPort("evil.test", port)
		assertRefusedFast(t, w.socks, custom)
		if got := w.directDials(); !slices.Equal(got, []string{"test.ru:80"}) {
			t.Fatalf("direct dials = %v, want [test.ru:80]: the exit's own entry must not steer the client", got)
		}
	})

	t.Run("network", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		w := newDirectWorld(t, ctx, "deny_cidrs: [\"preset:ru\", \"127.0.0.1\"]\n", "")
		_, port, _ := net.SplitHostPort(w.echo)
		allowed := echoServer(t, "127.0.0.2:0") // loopback alias outside deny_cidrs
		yandex := net.JoinHostPort("77.88.8.8", port)
		waitUntil(t, "tunnel echo", 20*time.Second, func() error {
			return echoThrough(w.socks, allowed, []byte("via exit"))
		})

		if !w.viaTunnel(t, allowed) {
			t.Fatal("a target outside deny_cidrs bypassed the tunnel")
		}
		if w.viaTunnel(t, yandex) { // the recording dialer lands it on the echo server
			t.Fatal("an IP target in the exit's preset networks crossed the exit link")
		}
		assertRefusedFast(t, w.socks, w.echo) // 127.0.0.1: the exit's own entry
		if got := w.directDials(); !slices.Equal(got, []string{yandex}) {
			t.Fatalf("direct dials = %v, want [%s]: the exit's own entry must not steer the client", got, yandex)
		}
	})
}

// TestBridgeServerPolicy: a tunnel-mode client gets the exit's deny
// policy through the bridge untouched, and a relay-mode client gets
// the bridge's own instead.
func TestBridgeServerPolicy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newWorld(t, ctx, "deny_domains: [\"preset:ru\"]\n", "deny_cidrs: [\"preset:ru\"]\n")
	echo := echoServer(t, "127.0.0.1:0")
	_, port, _ := net.SplitHostPort(echo)
	ruDomain, ruAddr := net.JoinHostPort("test.ru", port), net.JoinHostPort("77.88.8.8", port)

	tunnelled := &directWorld{socks: freePort(t), echo: echo}
	tunnelled.start(ctx, clientCfg(w.bridgeAdr, w.exitKP.Public, w.userKP, tunnelled.socks))
	relayed := &directWorld{socks: freePort(t), echo: echo}
	relayed.start(ctx, clientCfg(w.bridgeAdr, w.bridgeKP.Public, w.localUserKP, relayed.socks))

	for _, tc := range []struct {
		name   string
		client *directWorld
		direct string
	}{
		{"tunnel", tunnelled, ruDomain}, // the exit's deny_domains
		{"relay", relayed, ruAddr},      // the bridge's deny_cidrs
	} {
		waitUntil(t, tc.name+" echo", 20*time.Second, func() error {
			return echoThrough(tc.client.socks, echo, []byte("via exit"))
		})
		if err := echoThrough(tc.client.socks, tc.direct, []byte("direct")); err != nil {
			t.Fatalf("%s client, %s: %v", tc.name, tc.direct, err)
		}
		if got := tc.client.directDials(); !slices.Equal(got, []string{tc.direct}) {
			t.Fatalf("%s client dialed %v direct, want only %s", tc.name, got, tc.direct)
		}
	}
	// The exit's policy is not the relay client's: the bridge relays
	// test.ru on to the exit, which refuses it.
	assertRefusedFast(t, relayed.socks, ruDomain)
	if got := relayed.directDials(); !slices.Equal(got, []string{ruAddr}) {
		t.Fatalf("relay client dialed %v direct, want only %s", got, ruAddr)
	}
}
