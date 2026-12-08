// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package upstream maintains the multiplexed links a bridge keeps to
// its exit servers.
//
// A Pool is a set of N long-lived, authenticated VWP/1 client
// sessions to one exit. Every flow the bridge handles — thousands of
// user connections — becomes a stream on one of those sessions, so
// the bridge→exit path carries a handful of TCP/QUIC connections
// instead of one per user connection (as an L4 forwarder such as
// nginx `proxy_pass` / socat / iptables DNAT would). That is
//
//   - cheaper: no per-flow TCP + TLS + Noise handshake across the
//     border (new flows open in one RTT-free STREAM_OPEN frame),
//   - quieter: a DPI box sees a few steady HTTPS-like connections
//     instead of a fan-out that screams "proxy",
//   - more robust: sessions reconnect with backoff and stall detection
//     while new flows fail over to the remaining members.
//
// Several members per pool spread load over independent TCP
// connections (one lost packet stalls one member, not every user) and
// keep the bridge usable while a member reconnects.
//
// A Group is the set of pools (exits) a bridge may use, with a
// selection strategy.
package upstream

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/transport"
)

// DefaultConnections is the default number of sessions per pool.
const DefaultConnections = 2

// waitForSession bounds how long Open waits for a member to come up.
const waitForSession = 5 * time.Second

// Dialer produces one transport connection to the exit; satisfied by
// *transport.FallbackDialer (staggered multi-transport dial). HoldBack
// and Release move a transport that went silent behind the others and
// back, as the client does.
type Dialer interface {
	Dial(ctx context.Context) (transport.Conn, transport.Backend, error)
	HoldBack(b transport.Backend)
	Release()
}

// Pool is a set of multiplexed sessions to one exit server.
type Pool struct {
	name      string
	logger    *slog.Logger
	dialer    Dialer
	key       crypto.Keypair
	serverPub []byte
	device    *session.Device // announced by every member; nil = none
	members   []*member

	readyMu sync.Mutex
	ready   chan struct{} // closed (and replaced) whenever a member comes up
}

type member struct {
	idx  int
	sess atomic.Pointer[session.Session]
}

// PoolConfig configures NewPool.
type PoolConfig struct {
	Name string
	// Client is the exit's client configuration (servers, server key,
	// the bridge's own static key) — typically decoded from a veil://
	// link minted on the exit with `veil user show-config`.
	Client *config.ClientConfig
	// Connections is the number of parallel sessions (default 2).
	Connections int
	Logger      *slog.Logger
	// Dialer overrides the transport dialer (tests). nil = built from
	// Client.Servers.
	Dialer Dialer
	// DevicePlatform is the bridge's stable identity, which every member
	// announces to the exit as one device (session.DeviceID of it and the
	// account key), named DeviceName in the account's device list. An
	// exit that limits the account's devices refuses a session with no
	// device. "" announces none.
	DevicePlatform string
	DeviceName     string
}

// NewPool validates cfg and prepares (but does not start) a pool.
func NewPool(cfg PoolConfig) (*Pool, error) {
	if cfg.Client == nil {
		return nil, errors.New("upstream: nil client config")
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger = logger.With("upstream", cfg.Name)
	kp, err := client.LoadStaticKey(cfg.Client)
	if err != nil {
		return nil, fmt.Errorf("upstream %s: %w", cfg.Name, err)
	}
	// An exit's upstream is written by its operator, not handed out by
	// the panel: it connects to its first node, with no picking or
	// failover between nodes.
	node := cfg.Client.NodeList()[0]
	pub, err := crypto.DecodePublicKey(node.ServerStaticKeyB64)
	if err != nil || len(pub) != 32 {
		return nil, fmt.Errorf("upstream %s: bad server_static_key_b64", cfg.Name)
	}
	d := cfg.Dialer
	if d == nil {
		fb, err := client.BuildFallback(node.Servers, pub, logger)
		if err != nil {
			return nil, fmt.Errorf("upstream %s: %w", cfg.Name, err)
		}
		d = fb
	}
	n := cfg.Connections
	if n <= 0 {
		n = DefaultConnections
	}
	p := &Pool{
		name: cfg.Name, logger: logger, dialer: d,
		key: *kp, serverPub: pub,
		ready: make(chan struct{}),
	}
	if cfg.DevicePlatform != "" {
		p.device = &session.Device{ID: session.DeviceID(cfg.DevicePlatform, kp.Public), Name: cfg.DeviceName}
	}
	for i := 0; i < n; i++ {
		p.members = append(p.members, &member{idx: i})
	}
	return p, nil
}

// Name returns the pool's configured name.
func (p *Pool) Name() string { return p.name }

// ServerPub returns the exit's static public key.
func (p *Pool) ServerPub() []byte { return p.serverPub }

// Run keeps every member session up until ctx ends.
func (p *Pool) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, m := range p.members {
		wg.Add(1)
		go func(m *member) { defer wg.Done(); p.keep(ctx, m) }(m)
	}
	wg.Wait()
}

// keep is one member's connect / run / reconnect loop.
func (p *Pool) keep(ctx context.Context, m *member) {
	const minBackoff, maxBackoff, stable = 500 * time.Millisecond, 30 * time.Second, 30 * time.Second
	backoff := minBackoff
	log := p.logger.With("member", m.idx)
	for ctx.Err() == nil {
		sess, backend, err := p.connect(ctx)
		if err != nil {
			log.Warn("upstream connect failed", "err", err, "backoff", backoff)
			if !sleep(ctx, backoff) {
				return
			}
			backoff = min(backoff*2, maxBackoff)
			continue
		}
		up := time.Now()
		log.Info("upstream session up", "transport", backend.Label, "cipher", sess.Cipher().String())
		m.sess.Store(sess)
		p.signalReady()

		done := make(chan error, 1)
		go func() { done <- sess.Run() }()
		select {
		case err = <-done:
		case <-ctx.Done():
			m.sess.Store(nil)
			_ = sess.Close()
			return
		}
		m.sess.Store(nil)
		_ = sess.Close()
		if cause := sess.CloseCause(); cause != nil {
			err = cause
		}
		if time.Since(up) >= stable {
			backoff = minBackoff
			p.dialer.Release()
		} else if client.Froze(err) {
			// The path stopped carrying this transport soon after it
			// connected; the next dial tries the others first.
			p.dialer.HoldBack(backend)
		}
		log.Warn("upstream session lost, reconnecting", "err", err,
			"lived", time.Since(up).Round(time.Second), "backoff", backoff)
		if !sleep(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// upstreamHandshakeTimeout bounds the session handshake to the exit: a
// path that accepts the connection but never answers (e.g. TSPU
// blackholing) must not hang the member forever.
const upstreamHandshakeTimeout = 20 * time.Second

func (p *Pool) connect(ctx context.Context) (*session.Session, transport.Backend, error) {
	dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, backend, err := p.dialer.Dial(dctx)
	if err != nil {
		return nil, backend, err
	}
	est, err := client.Handshake(ctx, conn, &p.key, p.serverPub, upstreamHandshakeTimeout, p.device)
	if errors.Is(err, client.ErrHandshakeTimeout) {
		p.dialer.HoldBack(backend)
	}
	if err != nil {
		_ = conn.Close()
		return nil, backend, fmt.Errorf("handshake over %s: %w", backend.Label, err)
	}
	sess := session.New(session.NewSecureChannel(conn, est), session.Options{
		Role:   session.RoleClient,
		Logger: p.logger,
	})
	return sess, backend, nil
}

func (p *Pool) signalReady() {
	p.readyMu.Lock()
	close(p.ready)
	p.ready = make(chan struct{})
	p.readyMu.Unlock()
}

func (p *Pool) readyCh() <-chan struct{} {
	p.readyMu.Lock()
	defer p.readyMu.Unlock()
	return p.ready
}

// live returns the member sessions that are currently up.
func (p *Pool) live() []*session.Session {
	out := make([]*session.Session, 0, len(p.members))
	for _, m := range p.members {
		if s := m.sess.Load(); s != nil && s.CloseCause() == nil {
			out = append(out, s)
		}
	}
	return out
}

// Healthy reports whether at least one member session is up.
func (p *Pool) Healthy() bool { return len(p.live()) > 0 }

// RTT is the best smoothed RTT among live members (0 = unknown / down).
func (p *Pool) RTT() time.Duration {
	var best time.Duration
	for _, s := range p.live() {
		if r := s.RTT(); r > 0 && (best == 0 || r < best) {
			best = r
		}
	}
	return best
}

// Streams is the number of open streams across live members.
func (p *Pool) Streams() int {
	n := 0
	for _, s := range p.live() {
		n += s.NumStreams()
	}
	return n
}

// Open opens a stream of typ to target on the least-loaded live
// member, waiting up to waitForSession for one to come up.
func (p *Pool) Open(ctx context.Context, target frame.Address, typ frame.StreamType) (*session.Stream, error) {
	deadline := time.NewTimer(waitForSession)
	defer deadline.Stop()
	for {
		ready := p.readyCh()
		var lastErr error
		for _, s := range leastLoaded(p.live()) {
			st, err := s.OpenStreamWithType(ctx, target, typ)
			if err == nil {
				return st, nil
			}
			lastErr = err
		}
		select {
		case <-ready:
		case <-deadline.C:
			if lastErr == nil {
				lastErr = errors.New("no session up")
			}
			return nil, fmt.Errorf("upstream %s: %w", p.name, lastErr)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// leastLoaded orders sessions by open-stream count (ascending).
func leastLoaded(ss []*session.Session) []*session.Session {
	type ls struct {
		s *session.Session
		n int
	}
	v := make([]ls, len(ss))
	for i, s := range ss {
		v[i] = ls{s, s.NumStreams()}
	}
	for i := 1; i < len(v); i++ { // tiny N: insertion sort
		for j := i; j > 0 && v[j].n < v[j-1].n; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
	for i := range v {
		ss[i] = v[i].s
	}
	return ss
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
