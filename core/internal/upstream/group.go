// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package upstream

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"

	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/session"
)

// Strategy selects among a group's pools.
type Strategy string

const (
	// LeastRTT prefers the healthy pool with the lowest measured RTT
	// (ties and unknown RTTs fall back to the configured order).
	LeastRTT Strategy = "least-rtt"
	// Failover always uses the first healthy pool in configured order.
	Failover Strategy = "failover"
	// RoundRobin rotates new flows across healthy pools.
	RoundRobin Strategy = "round-robin"
)

// Group is the set of exits a bridge forwards to.
type Group struct {
	pools    []*Pool
	strategy Strategy
	rr       atomic.Uint64
}

// NewGroup builds a group. An empty strategy means LeastRTT.
func NewGroup(strategy Strategy, pools ...*Pool) (*Group, error) {
	switch strategy {
	case "":
		strategy = LeastRTT
	case LeastRTT, Failover, RoundRobin:
	default:
		return nil, fmt.Errorf("upstream: unknown strategy %q", strategy)
	}
	if len(pools) == 0 {
		return nil, errors.New("upstream: group has no pools")
	}
	return &Group{pools: pools, strategy: strategy}, nil
}

// Pools returns the group's pools in configured order.
func (g *Group) Pools() []*Pool { return g.pools }

// Run starts every pool and blocks until ctx ends.
func (g *Group) Run(ctx context.Context) {
	done := make(chan struct{}, len(g.pools))
	for _, p := range g.pools {
		go func(p *Pool) { p.Run(ctx); done <- struct{}{} }(p)
	}
	for range g.pools {
		<-done
	}
}

// ByServerKey returns the sub-group of pools whose exit has the given
// static public key (tunnel mode routes by the key the client
// authenticated against), or nil if none.
func (g *Group) ByServerKey(pub []byte) *Group {
	var sel []*Pool
	for _, p := range g.pools {
		if bytes.Equal(p.serverPub, pub) {
			sel = append(sel, p)
		}
	}
	if len(sel) == 0 {
		return nil
	}
	return &Group{pools: sel, strategy: g.strategy}
}

// order returns pools in preference order: healthy ones first, ranked
// by strategy, then unhealthy ones (Open waits on those).
func (g *Group) order() []*Pool {
	healthy := make([]*Pool, 0, len(g.pools))
	var down []*Pool
	for _, p := range g.pools {
		if p.Healthy() {
			healthy = append(healthy, p)
		} else {
			down = append(down, p)
		}
	}
	switch g.strategy {
	case LeastRTT:
		slices.SortStableFunc(healthy, func(a, b *Pool) int {
			ra, rb := a.RTT(), b.RTT()
			switch {
			case ra == 0 && rb == 0:
				return 0
			case ra == 0:
				return 1
			case rb == 0:
				return -1
			}
			// Within 10 % counts as a tie: don't flap between exits.
			if diff := ra - rb; diff > ra/10 || -diff > ra/10 {
				return int(ra - rb)
			}
			return a.Streams() - b.Streams()
		})
	case RoundRobin:
		if n := len(healthy); n > 1 {
			k := int(g.rr.Add(1) % uint64(n))
			healthy = append(healthy[k:], healthy[:k]...)
		}
	}
	return append(healthy, down...)
}

// Open opens a stream on the best pool, failing over to the others.
func (g *Group) Open(ctx context.Context, target frame.Address, typ frame.StreamType) (*session.Stream, error) {
	// Healthy pools come first and answer immediately; a down pool is
	// only reached (and waited on, up to waitForSession) when every
	// healthy one failed. The whole attempt is capped.
	ctx, cancel := context.WithTimeout(ctx, 2*waitForSession)
	defer cancel()
	var errs []error
	for _, p := range g.order() {
		st, err := p.Open(ctx, target, typ)
		if err == nil {
			return st, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}
