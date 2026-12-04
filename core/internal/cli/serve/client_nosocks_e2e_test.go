// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package serve

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
)

// TestClientWithoutSOCKS5KeepsItsSession: a mobile client carries
// traffic in-process, so another app holding its SOCKS5 port must not
// end the session (iOS shares loopback ports between apps).
func TestClientWithoutSOCKS5KeepsItsSession(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	userKeyPath, user := writeKey(t, dir, "user.key")
	exitAddr, exitKP := startExit(t, ctx, dir, "exit", realityTarget(t), "", user.Public)

	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()

	cfg := &config.ClientConfig{
		Servers:            []config.ClientServer{{Type: config.TransportReality, Addr: exitAddr, SNI: "example.com"}},
		ServerStaticKeyB64: crypto.EncodePublicKey(exitKP.Public),
		StaticKeyPath:      userKeyPath,
		SOCKS5Listen:       taken.Addr().String(),
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	connected := make(chan struct{}, 1)
	c := client.New(cfg, nil, client.ListenerFunc(func(e client.Event) {
		if e.Type == client.EventConnected {
			select {
			case connected <- struct{}{}:
			default:
			}
		}
	}))
	c.DisableSOCKS5()
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()

	select {
	case <-connected:
	case err := <-done:
		t.Fatalf("Run ended before connecting: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("client never connected")
	}
	select {
	case err := <-done:
		t.Fatalf("Run ended with its session up: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	if c.Session() == nil {
		t.Fatal("session dropped")
	}
}
