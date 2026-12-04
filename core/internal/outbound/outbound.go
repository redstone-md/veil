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
	"errors"
	"net"
	"sync/atomic"
	"time"

	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/route"
)

// DialFunc opens a connection outside the tunnel. It has the shape of
// net.Dialer.DialContext; for "udp" it returns a connected socket on
// which each Read and Write is one datagram. An error wrapping
// ErrNoBypass means the socket could not be kept out of the VPN and
// was never connected.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// ErrNoBypass marks a direct dial the platform refused to keep out of
// its VPN. A TUN front end sends such a flow through the tunnel
// instead, where the exit's deny policy still applies.
var ErrNoBypass = errors.New("outbound: socket cannot bypass the VPN")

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
	// required are the rules the connected server requires direct: the
	// known presets of its deny policy. They apply on top of rules and
	// no setting turns them off; each session's handshake replaces them.
	required atomic.Pointer[route.Rules]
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
	if !ok {
		rule, ok = r.required.Load().Match(target)
	}
	return Decision{Direct: ok, Rule: rule}
}

// SetRequired installs the rules the connected server requires direct,
// replacing the previous server's; nil clears them.
func (r *Router) SetRequired(rules *route.Rules) {
	r.required.Store(rules)
}

// HasRequired reports whether the connected server requires any target
// direct.
func (r *Router) HasRequired() bool {
	return r != nil && !r.required.Load().Empty()
}

// udpDialTimeout bounds opening a direct UDP socket, which may resolve
// a domain first. Callers wait on it inline (a SOCKS5 association's
// single reader, a TUN flow being set up), so a slow resolver must not
// stall them for long.
const udpDialTimeout = 5 * time.Second

// Dial opens a direct connection to target over network ("tcp",
// "udp"). A UDP dial gives up after udpDialTimeout.
func (r *Router) Dial(ctx context.Context, network string, target frame.Address) (net.Conn, error) {
	if network == "udp" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, udpDialTimeout)
		defer cancel()
	}
	return r.dial(ctx, network, target.String())
}

// DialDirectOr opens a flow the router sends direct: a socket dialed to
// target over network and adapted by direct, or, when the platform
// cannot keep that socket out of its VPN (ErrNoBypass), the flow's
// tunnel side.
func DialDirectOr[C any](ctx context.Context, r *Router, network string, target frame.Address,
	direct func(net.Conn) C, tunnel func(context.Context) (C, error)) (C, error) {
	c, err := r.Dial(ctx, network, target)
	if errors.Is(err, ErrNoBypass) {
		return tunnel(ctx)
	}
	if err != nil {
		var none C
		return none, err
	}
	return direct(c), nil
}
