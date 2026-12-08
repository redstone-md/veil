// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/transport"
	"github.com/redstone-md/veil/core/internal/transport/quictr"
)

// ErrNoNodes: the chosen group, or the pinned node, has no node to
// connect to.
var ErrNoNodes = errors.New("no node to connect to")

// probeTimeout bounds each node's latency probe.
const probeTimeout = 2 * time.Second

// Nodes within acceptFactor times the best latency, or acceptSlack
// above it when that is more, count as equally close; the least loaded
// of them wins.
const (
	acceptFactor = 1.5
	acceptSlack  = 40 * time.Millisecond
)

// ProbeFunc measures how long a node takes to answer; an error ranks the
// node after every node that answered.
type ProbeFunc func(ctx context.Context, node config.ClientNode) (time.Duration, error)

// NodePicker chooses the node the client connects to and the next one
// when it fails. The candidates are the pinned node, else the chosen
// group's nodes, else (Auto) every node. Among them the nodes close to
// the lowest probed latency are acceptable and the least loaded of
// those wins, a tie going to chance; the others follow by latency, and
// nodes whose probe failed come last. A node is kept until Fail: load
// changes never move a working client. Its methods are safe for
// concurrent use.
type NodePicker struct {
	group, pinned string
	probe         ProbeFunc

	mu      sync.Mutex
	rng     *rand.Rand
	nodes   []config.ClientNode
	load    map[string]int           // node ID -> live sessions
	latency map[string]time.Duration // the last probe round's answers
	probed  bool
	failed  map[string]bool
	current string // ID of the node Next last returned
}

// NewNodePicker returns a picker over nodes for group ("" = Auto) or
// the pinned node ID, which overrides group. A nil probe is probeTCP; a
// nil rng is seeded at random. Nodes without an ID get one from their
// position ("#1", ...) so each stays distinct.
func NewNodePicker(nodes []config.ClientNode, group, pinned string, probe ProbeFunc, rng *rand.Rand) *NodePicker {
	if probe == nil {
		probe = probeTCP
	}
	if rng == nil {
		rng = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	}
	return &NodePicker{
		group: group, pinned: pinned, probe: probe, rng: rng,
		nodes:  withIDs(nodes),
		failed: map[string]bool{},
	}
}

// withIDs returns nodes with an ID from its position on each node that
// has none.
func withIDs(nodes []config.ClientNode) []config.ClientNode {
	out := slices.Clone(nodes)
	for i := range out {
		if out[i].ID == "" {
			out[i].ID = fmt.Sprintf("#%d", i+1)
		}
	}
	return out
}

// Next returns the node to connect to: the current one until it fails,
// then the best candidate not yet failed. The candidates are probed on
// the first pick and again once every one of them has failed, which
// also forgets the failures. A single candidate is never probed.
func (p *NodePicker) Next(ctx context.Context) (config.ClientNode, error) {
	p.mu.Lock()
	cands := p.candidates()
	if i := slices.IndexFunc(cands, func(n config.ClientNode) bool { return n.ID == p.current }); i >= 0 && !p.failed[p.current] {
		p.mu.Unlock()
		return cands[i], nil
	}
	reprobe := len(cands) > 1 && (!p.probed || len(p.untried(cands)) == 0)
	p.mu.Unlock()

	if reprobe {
		latency := probeAll(ctx, p.probe, cands)
		if err := ctx.Err(); err != nil {
			return config.ClientNode{}, err
		}
		p.mu.Lock()
		p.latency, p.probed = latency, true
		p.mu.Unlock()
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	cands = p.candidates()
	if len(cands) == 0 {
		return config.ClientNode{}, ErrNoNodes
	}
	left := p.untried(cands)
	if len(left) == 0 {
		clear(p.failed)
		left = cands
	}
	best := p.rank(left)[0]
	p.current = best.ID
	return best, nil
}

// Fail marks a node as down, so Next moves to another. A pinned node is
// retried all the same.
func (p *NodePicker) Fail(node string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failed[node] = true
}

// SetLoad replaces the live session count of each node (node ID ->
// sessions). It weighs only on the next move, never on a working node.
func (p *NodePicker) SetLoad(load map[string]int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.load = maps.Clone(load)
}

// SetNodes replaces the node directory. The current node is kept,
// updated, while the directory still has it; otherwise Next picks again.
// Nodes it adds are not probed until the next probe round.
func (p *NodePicker) SetNodes(nodes []config.ClientNode) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.nodes = withIDs(nodes)
}

// hasUntried reports whether a candidate has not failed yet, so a move
// to it needs no backoff.
func (p *NodePicker) hasUntried() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.untried(p.candidates())) > 0
}

// list returns every node of the directory.
func (p *NodePicker) list() []config.ClientNode {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.nodes)
}

// logAttrs describes node for a log line: its name, ID, and the probed
// latency and load when known.
func (p *NodePicker) logAttrs(node config.ClientNode) []any {
	p.mu.Lock()
	defer p.mu.Unlock()
	attrs := []any{"node", node.Name, "id", node.ID}
	if d, ok := p.latency[node.ID]; ok {
		attrs = append(attrs, "latency", d)
	}
	if n, ok := p.load[node.ID]; ok {
		attrs = append(attrs, "load", n)
	}
	return attrs
}

func (p *NodePicker) find(id string) (config.ClientNode, bool) {
	i := slices.IndexFunc(p.nodes, func(n config.ClientNode) bool { return n.ID == id })
	if i < 0 {
		return config.ClientNode{}, false
	}
	return p.nodes[i], true
}

// candidates returns the nodes Next may choose from. Callers hold mu.
func (p *NodePicker) candidates() []config.ClientNode {
	if p.pinned != "" {
		if n, ok := p.find(p.pinned); ok {
			return []config.ClientNode{n}
		}
		return nil
	}
	if p.group == "" {
		return slices.Clone(p.nodes)
	}
	return slices.DeleteFunc(slices.Clone(p.nodes), func(n config.ClientNode) bool { return n.Group != p.group })
}

// untried returns the nodes of cands that have not failed. Callers hold mu.
func (p *NodePicker) untried(cands []config.ClientNode) []config.ClientNode {
	return slices.DeleteFunc(slices.Clone(cands), func(n config.ClientNode) bool { return p.failed[n.ID] })
}

// rank orders nodes best first: the acceptable ones by load (ties at
// random), then the rest by latency, then those without one. Callers
// hold mu.
func (p *NodePicker) rank(nodes []config.ClientNode) []config.ClientNode {
	var timed, silent []config.ClientNode
	for _, n := range nodes {
		if _, ok := p.latency[n.ID]; ok {
			timed = append(timed, n)
		} else {
			silent = append(silent, n)
		}
	}
	slices.SortStableFunc(timed, func(a, b config.ClientNode) int {
		return cmp.Compare(p.latency[a.ID], p.latency[b.ID])
	})
	if len(timed) > 0 {
		best := p.latency[timed[0].ID]
		limit := max(time.Duration(float64(best)*acceptFactor), best+acceptSlack)
		n := 0
		for n < len(timed) && p.latency[timed[n].ID] <= limit {
			n++
		}
		near := timed[:n]
		p.rng.Shuffle(len(near), func(i, j int) { near[i], near[j] = near[j], near[i] })
		slices.SortStableFunc(near, func(a, b config.ClientNode) int {
			return cmp.Compare(p.load[a.ID], p.load[b.ID])
		})
	}
	return append(timed, silent...)
}

// probeAll probes every node at once, each for at most probeTimeout,
// and returns the latency of those that answered.
func probeAll(ctx context.Context, probe ProbeFunc, nodes []config.ClientNode) map[string]time.Duration {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		latency = make(map[string]time.Duration, len(nodes))
	)
	for _, n := range nodes {
		wg.Go(func() {
			d, err := probe(ctx, n)
			if err != nil {
				return
			}
			mu.Lock()
			latency[n.ID] = d
			mu.Unlock()
		})
	}
	wg.Wait()
	return latency
}

// probeTCP times a connection to the node's first TCP endpoint (Reality,
// WSS), or else a QUIC handshake with its first QUIC endpoint, and hangs
// up. probeAll bounds it.
func probeTCP(ctx context.Context, node config.ClientNode) (time.Duration, error) {
	overTCP := func(s config.ClientServer) bool {
		return s.Type == config.TransportReality || s.Type == config.TransportWSS
	}
	start := time.Now()
	if i := slices.IndexFunc(node.Servers, overTCP); i >= 0 {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "tcp", node.Servers[i].Addr)
		if err != nil {
			return 0, err
		}
		took := time.Since(start)
		_ = conn.Close()
		return took, nil
	}
	if len(node.Servers) == 0 {
		return 0, errors.New("node has no endpoint")
	}
	// A bare handshake: opening a stream would make the server start
	// a session handshake on it.
	conn, err := quic.DialAddr(ctx, node.Servers[0].Addr, &tls.Config{
		InsecureSkipVerify: true, // the probe only times the answer
		NextProtos:         []string{quictr.ALPN},
		MinVersion:         tls.VersionTLS13,
	}, nil)
	if err != nil {
		return 0, err
	}
	took := time.Since(start)
	_ = conn.CloseWithError(0, "")
	return took, nil
}

// nodeDialers gives the reconnect loop a dialer for the node the picker
// chooses. Each node's dialer is built once and kept, with the transports
// held back on it, while the node's settings stay the same.
type nodeDialers struct {
	picker *NodePicker
	build  func(servers []config.ClientServer, serverPub []byte) (*transport.FallbackDialer, error)
	logger *slog.Logger

	built       map[string]*nodeDialer // node ID ->
	lastSession string                 // ID of the node the last session ran on
}

// nodeDialer is one node's dialer and key.
type nodeDialer struct {
	node      config.ClientNode
	serverPub []byte
	fb        *transport.FallbackDialer
}

func newNodeDialers(
	picker *NodePicker,
	build func([]config.ClientServer, []byte) (*transport.FallbackDialer, error),
	logger *slog.Logger,
) *nodeDialers {
	return &nodeDialers{picker: picker, build: build, logger: logger, built: map[string]*nodeDialer{}}
}

// prepare builds every node's dialer up front, so a bad key or transport
// fails the client before it starts.
func (s *nodeDialers) prepare() error {
	for _, n := range s.picker.list() {
		if _, err := s.dialer(n); err != nil {
			return err
		}
	}
	return nil
}

// next returns the dialer of the node to connect to.
func (s *nodeDialers) next(ctx context.Context) (*nodeDialer, error) {
	node, err := s.picker.Next(ctx)
	if err != nil {
		return nil, err
	}
	return s.dialer(node)
}

// dialer returns node's dialer, built anew when the node is new or its
// settings changed.
func (s *nodeDialers) dialer(node config.ClientNode) (*nodeDialer, error) {
	if d, ok := s.built[node.ID]; ok && reflect.DeepEqual(d.node, node) {
		return d, nil
	}
	d, err := s.buildNode(node)
	if err != nil {
		if node.Name != "" {
			err = fmt.Errorf("node %s: %w", node.Name, err)
		}
		return nil, err
	}
	s.built[node.ID] = d
	return d, nil
}

func (s *nodeDialers) buildNode(node config.ClientNode) (*nodeDialer, error) {
	pub, err := crypto.DecodePublicKey(node.ServerStaticKeyB64)
	if err != nil {
		return nil, fmt.Errorf("server static key: %w", err)
	}
	fb, err := s.build(node.Servers, pub)
	if err != nil {
		return nil, fmt.Errorf("transports: %w", err)
	}
	return &nodeDialer{node: node, serverPub: pub, fb: fb}, nil
}

// connected logs the node a session came up on when it is not the one
// the previous session ran on.
func (s *nodeDialers) connected(ctx context.Context, d *nodeDialer) {
	if d.node.ID == s.lastSession {
		return
	}
	s.lastSession = d.node.ID
	s.logger.InfoContext(ctx, "connected to node", s.picker.logAttrs(d.node)...)
}

// fail marks d's node as down and reports whether another node is left
// to try before the backoff applies.
func (s *nodeDialers) fail(d *nodeDialer) bool {
	s.picker.Fail(d.node.ID)
	return s.picker.hasUntried()
}
