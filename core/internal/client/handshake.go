// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"context"
	"errors"
	"time"

	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/transport"
)

// defaultHandshakeTimeout is how long the session handshake may take
// over a transport that has connected. The handshake is one round trip
// (two messages, then the client's third), so a server that has not
// answered by then is behind a path that swallows the traffic.
const defaultHandshakeTimeout = 10 * time.Second

// ErrHandshakeTimeout: the server did not finish the handshake in time.
var ErrHandshakeTimeout = errors.New("session handshake timed out")

// Handshake runs the session handshake as the initiator over conn, for
// the client and for a bridge's upstream. Its reads have no deadline of
// their own, so closing conn is what stops a server that never answers:
// when ctx ends, or after timeout, which then fails with
// ErrHandshakeTimeout. A caller that gets ErrHandshakeTimeout should
// hold the transport back (transport.FallbackDialer.HoldBack). device is
// announced to the server in message 3; nil announces none.
func Handshake(ctx context.Context, conn transport.Conn, staticKP *crypto.Keypair, serverPub []byte, timeout time.Duration, device *session.Device) (*session.Established, error) {
	hsCtx, cancel := context.WithTimeoutCause(ctx, timeout, ErrHandshakeTimeout)
	defer cancel()
	stopClosing := context.AfterFunc(hsCtx, func() { _ = conn.Close() })
	established, err := session.HandshakeAsInitiator(conn, *staticKP, serverPub, device)
	if !stopClosing() {
		// conn was closed under the handshake, even if it then
		// finished: the session cannot run on it.
		if errors.Is(context.Cause(hsCtx), ErrHandshakeTimeout) {
			return nil, ErrHandshakeTimeout
		}
		return nil, ctx.Err()
	}
	return established, err
}
