// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/redstone-md/veil/core/internal/crypto"
)

// silentPeer is a transport that connected and then carries nothing:
// what the client writes is read and dropped, and nothing comes back.
func silentPeer(t *testing.T) net.Conn {
	t.Helper()
	conn, peer := net.Pipe()
	go func() { _, _ = io.Copy(io.Discard, peer) }()
	t.Cleanup(func() { _ = peer.Close() })
	return conn
}

func handshakeKeys(t *testing.T) (*crypto.Keypair, []byte) {
	t.Helper()
	client, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	server, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	return client, server.Public
}

// A server that never answers fails the handshake after
// handshakeTimeout instead of holding Connecting forever.
func TestHandshakeTimesOutOnASilentPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		kp, serverPub := handshakeKeys(t)
		c := &Client{handshakeTimeout: 10 * time.Second}
		start := time.Now()
		_, err := c.handshake(t.Context(), silentPeer(t), kp, serverPub)
		if !errors.Is(err, errHandshakeTimeout) {
			t.Fatalf("err = %v, want errHandshakeTimeout", err)
		}
		if got := time.Since(start); got != 10*time.Second {
			t.Errorf("gave up after %v, want 10s", got)
		}
	})
}

// Stopping the client during the handshake is a cancel, not a timeout,
// so the transport is not held back for it.
func TestHandshakeStopsWithTheClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		kp, serverPub := handshakeKeys(t)
		c := &Client{handshakeTimeout: 10 * time.Second}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		_, err := c.handshake(ctx, silentPeer(t), kp, serverPub)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	})
}
