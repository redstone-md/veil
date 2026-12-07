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

// errHandshakeTimeout: the server did not finish the handshake within
// the client's handshakeTimeout.
var errHandshakeTimeout = errors.New("session handshake timed out")

// handshake runs the session handshake over conn. Its reads have no
// deadline of their own, so closing conn is what stops a server that
// never answers: when ctx ends, or after handshakeTimeout, which then
// fails with errHandshakeTimeout.
func (c *Client) handshake(ctx context.Context, conn transport.Conn, staticKP *crypto.Keypair, serverPub []byte) (*session.Established, error) {
	hsCtx, cancel := context.WithTimeoutCause(ctx, c.handshakeTimeout, errHandshakeTimeout)
	defer cancel()
	stopClosing := context.AfterFunc(hsCtx, func() { _ = conn.Close() })
	established, err := session.HandshakeAsInitiator(conn, *staticKP, serverPub)
	if !stopClosing() {
		// conn was closed under the handshake, even if it then
		// finished: the session cannot run on it.
		if errors.Is(context.Cause(hsCtx), errHandshakeTimeout) {
			return nil, errHandshakeTimeout
		}
		return nil, ctx.Err()
	}
	return established, err
}
