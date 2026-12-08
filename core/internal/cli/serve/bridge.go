// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package serve

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/relay"
	"github.com/redstone-md/veil/core/internal/route"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/sharelink"
	"github.com/redstone-md/veil/core/internal/transport"
	"github.com/redstone-md/veil/core/internal/transport/realitytr"
	"github.com/redstone-md/veil/core/internal/upstream"
)

// bridge is the upstream side of a server configured with upstreams.
type bridge struct {
	group *upstream.Group
	rules *route.Rules

	// Reality tunnel routing: realitySecrets[i] is derived from the
	// static key of keyGroups[i]'s exits; a client presenting secret
	// i+1 (0 is this server's own) is tunnelled to keyGroups[i].
	realitySecrets [][]byte
	keyGroups      []*upstream.Group
}

// buildBridge sets up the upstreams of cfg for the server whose static
// public key is serverPub. Each announces the bridge to its exit as one
// device, identified by that key.
func buildBridge(cfg *config.ServerConfig, serverPub []byte) (*bridge, error) {
	identity, name := crypto.EncodePublicKey(serverPub), bridgeDeviceName()
	var pools []*upstream.Pool
	for _, u := range cfg.Upstreams {
		cc := u.ClientConfig
		if u.Link != "" {
			dec, err := sharelink.Decode(u.Link)
			if err != nil {
				return nil, fmt.Errorf("upstream %s: link: %w", u.Name, err)
			}
			cc = *dec
		}
		if err := cc.Validate(); err != nil {
			return nil, fmt.Errorf("upstream %s: %w", u.Name, err)
		}
		p, err := upstream.NewPool(upstream.PoolConfig{
			Name: u.Name, Client: &cc, Connections: u.Connections, Logger: slog.Default(),
			DevicePlatform: identity, DeviceName: name,
		})
		if err != nil {
			return nil, err
		}
		pools = append(pools, p)
		slog.Info("upstream configured", "name", u.Name,
			"exit_key", crypto.EncodePublicKey(p.ServerPub()),
			"connections", max(u.Connections, 0))
	}
	group, err := upstream.NewGroup(upstream.Strategy(cfg.Routing.Strategy), pools...)
	if err != nil {
		return nil, err
	}
	rules, err := cfg.Routing.Rules()
	if err != nil {
		return nil, err
	}
	b := &bridge{group: group, rules: rules}

	// One Reality secret per distinct exit key.
	var seen [][]byte
	for _, p := range pools {
		pub := p.ServerPub()
		dup := false
		for _, k := range seen {
			if bytes.Equal(k, pub) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		seen = append(seen, pub)
		sec, err := realitytr.DeriveAuthSecret(pub)
		if err != nil {
			return nil, err
		}
		b.realitySecrets = append(b.realitySecrets, sec)
		b.keyGroups = append(b.keyGroups, group.ByServerKey(pub))
	}
	return b, nil
}

// tunnelListener wraps a tunnel-mode listener so that every accepted
// connection carries its routing decision.
func (b *bridge) tunnelListener(ln transport.Listener, reality bool) transport.Listener {
	route := func(c transport.Conn) *upstream.Group { return b.group }
	if reality {
		route = func(c transport.Conn) *upstream.Group {
			si, ok := c.(interface{ SecretIndex() int })
			if !ok {
				return b.group
			}
			idx := si.SecretIndex()
			if idx <= 0 || idx > len(b.keyGroups) {
				return nil // this server's own clients: terminate locally
			}
			return b.keyGroups[idx-1]
		}
	}
	return &routedListener{Listener: ln, route: route}
}

type routedListener struct {
	transport.Listener
	route func(transport.Conn) *upstream.Group
}

func (l *routedListener) Accept(ctx context.Context) (transport.Conn, error) {
	c, err := l.Listener.Accept(ctx)
	if err != nil {
		return nil, err
	}
	return &routedConn{Conn: c, group: l.route(c)}, nil
}

// routedConn is an accepted connection plus where it must go: group
// nil = handle locally.
type routedConn struct {
	transport.Conn
	group *upstream.Group
}

// tunnelConn forwards a client's transport connection — Noise
// handshake and all — as one tunnel stream over the bridge's
// multiplexed upstream sessions. The bridge never sees the client's
// keys, its destinations or its traffic.
func tunnelConn(ctx context.Context, conn transport.Conn, g *upstream.Group) {
	defer conn.Close()
	logger := slog.With("peer", conn.RemoteAddr().String(), "mode", "tunnel")
	st, err := g.Open(ctx, frame.TunnelTarget, frame.StreamTypeTunnel)
	if err != nil {
		logger.Warn("tunnel: no upstream available", "err", err)
		return
	}
	defer st.Close()
	logger.Debug("tunnel open", "stream", st.ID())
	relay.Pipe(st, conn, nil, nil)
}

// tunnelStreamConn presents a tunnel stream, on the exit, as the
// transport connection of the client session it carries.
type tunnelStreamConn struct {
	*session.Stream
	via net.Addr // the bridge's address
}

// Close fully tears the tunnel down: Stream.Close alone is a
// half-close, which would leave a pending Read (e.g. the handshake
// timeout firing mid-handshake) blocked.
func (c *tunnelStreamConn) Close() error {
	err := c.Stream.Close()
	_ = c.SetDeadline(time.Now())
	return err
}

func (c *tunnelStreamConn) LocalAddr() net.Addr { return nil }
func (c *tunnelStreamConn) RemoteAddr() net.Addr {
	return tunnelAddr{via: c.via}
}

type tunnelAddr struct{ via net.Addr }

func (tunnelAddr) Network() string { return "veil-tunnel" }
func (a tunnelAddr) String() string {
	if a.via == nil {
		return "tunnel"
	}
	return "tunnel-via-" + a.via.String()
}

// bridgeDeviceName is how an exit's device list shows this bridge:
// "<hostname> · bridge".
func bridgeDeviceName() string {
	if host, err := os.Hostname(); err == nil && host != "" {
		return host + " · bridge"
	}
	return "bridge"
}
