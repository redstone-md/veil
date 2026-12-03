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
// own dials what its exit denies itself, by domain and by network, so
// the exit never sees those flows; everything else still rides the
// tunnel.
func TestClientDirectByServerPolicy(t *testing.T) {
	t.Run("domain", func(t *testing.T) {
		logs := captureLogs(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		w := newDirectWorld(t, ctx, "deny_domains: [\"test.ru\"]\n", "")
		waitUntil(t, "tunnel echo", 20*time.Second, func() error {
			return echoThrough(w.socks, w.echo, []byte("via exit"))
		})

		if !w.viaTunnel(t, w.echo) {
			t.Fatal("an unmatched IP target bypassed the tunnel")
		}
		if w.viaTunnel(t, "test.ru:80") {
			t.Fatal("test.ru crossed the exit link though the exit denies it")
		}
		if got := w.directDials(); !slices.Equal(got, []string{"test.ru:80"}) {
			t.Fatalf("direct dials = %v, want [test.ru:80]", got)
		}
		if _, err := logs.denial("test.ru:80"); err == nil {
			t.Fatal("the exit saw and denied a flow the client should have sent direct")
		}
	})

	t.Run("network", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		w := newDirectWorld(t, ctx, "deny_cidrs: [\"127.0.0.1\"]\n", "")
		allowed := echoServer(t, "127.0.0.2:0") // loopback alias outside deny_cidrs
		waitUntil(t, "tunnel echo", 20*time.Second, func() error {
			return echoThrough(w.socks, allowed, []byte("via exit"))
		})

		if !w.viaTunnel(t, allowed) {
			t.Fatal("a target outside deny_cidrs bypassed the tunnel")
		}
		if w.viaTunnel(t, w.echo) {
			t.Fatal("an IP target inside the exit's deny_cidrs crossed the exit link")
		}
		if got := w.directDials(); !slices.Equal(got, []string{w.echo}) {
			t.Fatalf("direct dials = %v, want [%s]", got, w.echo)
		}
	})
}

// TestBridgeServerPolicy: a tunnel-mode client gets the exit's deny
// policy through the bridge untouched, and a relay-mode client gets
// the bridge's own.
func TestBridgeServerPolicy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newWorld(t, ctx, "deny_domains: [\"exit.test\"]\n", "deny_domains: [\"bridge.test\"]\n")
	echo := echoServer(t, "127.0.0.1:0")
	_, port, _ := net.SplitHostPort(echo)

	tunnelled := &directWorld{socks: freePort(t), echo: echo}
	tunnelled.start(ctx, clientCfg(w.bridgeAdr, w.exitKP.Public, w.userKP, tunnelled.socks))
	relayed := &directWorld{socks: freePort(t), echo: echo}
	relayed.start(ctx, clientCfg(w.bridgeAdr, w.bridgeKP.Public, w.localUserKP, relayed.socks))

	for _, tc := range []struct {
		name   string
		client *directWorld
		direct string
	}{
		{"tunnel", tunnelled, net.JoinHostPort("exit.test", port)},
		{"relay", relayed, net.JoinHostPort("bridge.test", port)},
	} {
		waitUntil(t, tc.name+" echo", 20*time.Second, func() error {
			return echoThrough(tc.client.socks, echo, []byte("via exit"))
		})
		if err := echoThrough(tc.client.socks, tc.direct, []byte("direct")); err != nil {
			t.Fatalf("%s client, %s: %v", tc.name, tc.direct, err)
		}
	}
	// The exit's policy is not the relay client's: the bridge relays
	// exit.test on to the exit, which refuses it.
	assertRefusedFast(t, relayed.socks, net.JoinHostPort("exit.test", port))

	for _, tc := range []struct {
		name   string
		client *directWorld
		want   string
	}{
		{"tunnel", tunnelled, "exit.test"},
		{"relay", relayed, "bridge.test"},
	} {
		if got := tc.client.directDials(); !slices.Equal(got, []string{net.JoinHostPort(tc.want, port)}) {
			t.Fatalf("%s client dialed %v direct, want only %s", tc.name, got, tc.want)
		}
	}
}
