// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package outbound decides, on the client, whether an outgoing flow
// rides the Veil tunnel or is dialed directly from the user's own
// address, and opens the direct ones.
//
// Every client front end (the SOCKS5 proxy, the flows of a TUN
// device) asks the same Router, so one rule set governs all of them. The
// tunnel side stays with the front end, which owns the session; the
// Router owns the direct side through a dial function the platform
// may replace (a socket protected from the VPN on Android, bound to
// the physical interface on Windows).
package outbound

import (
	"context"
	"net"

	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/route"
)

// DialFunc opens a connection outside the tunnel. It has the shape of
// net.Dialer.DialContext; for "udp" it returns a connected socket on
// which each Read and Write is one datagram.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// Decision is where one flow goes.
type Decision struct {
	// Direct is true when the flow bypasses the tunnel.
	Direct bool
	// Rule is the rule that sent the flow direct: a domain suffix or
	// a network.
	Rule string
}

// Router routes client flows by the client's direct rules. A nil
// Router sends everything through the tunnel.
type Router struct {
	rules *route.Rules
	dial  DialFunc
}

// New returns a Router sending targets that match rules direct,
// dialed with dial (a plain net.Dialer when nil).
func New(rules *route.Rules, dial DialFunc) *Router {
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	return &Router{rules: rules, dial: dial}
}

// Route decides where a flow to target goes. A domain target is
// matched by name only: resolving it here would query the local
// resolver for every tunnelled name. Anything unmatched takes the
// tunnel, where the exit's deny policy still applies.
func (r *Router) Route(target frame.Address) Decision {
	if r == nil {
		return Decision{}
	}
	rule, ok := r.rules.Match(target)
	return Decision{Direct: ok, Rule: rule}
}

// Dial opens a direct connection to target over network ("tcp",
// "udp").
func (r *Router) Dial(ctx context.Context, network string, target frame.Address) (net.Conn, error) {
	return r.dial(ctx, network, target.String())
}
