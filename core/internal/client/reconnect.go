// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/dpi/mimicry"
	"github.com/redstone-md/veil/core/internal/proxy"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/transport"
)

// Reconnect pacing: a failed attempt waits minBackoff, doubling up to
// maxBackoff until a session proves stable. A move to a node not tried
// yet waits only minBackoff.
const (
	minBackoff = 500 * time.Millisecond
	maxBackoff = 30 * time.Second
)

// reconnectLoop is the heart of session resilience. It picks a node,
// dials, runs, and restarts the encrypted session as long as ctx is
// alive, staying on a node while it works and moving to the next once
// it looks down. Once a node has been picked, a directory left with no
// node to use is waited out, not fatal. It returns nil once this device
// is removed (RemoveDevice). The SOCKS5 listener stays bound
// across iterations so user-facing applications never lose their proxy
// port; only the encrypted transport behind it churns.
func (c *Client) reconnectLoop(
	ctx context.Context,
	nodes *nodeDialers,
	staticKP *crypto.Keypair,
	socksProxy *proxy.SOCKS5Server,
	socksErr <-chan error,
) error {
	c.device.Store(c.deviceFor(staticKP.Public))
	c.removed.Store(false)
	backoff := minBackoff
	var wait time.Duration
	picked, starved := false, false
	for try := 1; ; try++ {
		if wait > 0 && !c.pause(ctx, wait) {
			return nil
		}
		if ctx.Err() != nil || c.removed.Load() {
			return nil
		}
		nd, err := nodes.next(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if !picked || !errors.Is(err, ErrNoNodes) {
				return c.fail("nodes", err)
			}
			if !starved {
				starved = true
				c.logger.Warn("no node to connect to, waiting for the directory to change")
				c.noNodes(true)
			}
			wait, backoff = backoff, nextBackoff(backoff, maxBackoff)
			continue
		}
		picked = true
		if starved {
			starved = false
			c.noNodes(false)
		}
		end := c.attempt(ctx, nodes, nd, staticKP, socksProxy, socksErr, try)
		if end.done {
			return end.err
		}
		if end.stable {
			// A fresh outage: start the backoff ladder over.
			backoff = minBackoff
			nodes.stable(nd)
		}
		if end.again {
			wait = 0
			continue
		}
		if end.nodeDown && nodes.fail(nd) {
			wait = minBackoff
			continue
		}
		wait, backoff = backoff, nextBackoff(backoff, maxBackoff)
	}
}

// attemptEnd says how one connection attempt ended.
type attemptEnd struct {
	done     bool // the client stops: err says why, nil when ctx ended
	err      error
	nodeDown bool // the node looks unreachable: move to another
	stable   bool // a session lived long enough to reset the backoff
	again    bool // reconnect at once: a device slot was freed
}

// attempt dials nd's node, runs the session handshake over the winning
// transport and then the session until it ends.
func (c *Client) attempt(
	ctx context.Context,
	nodes *nodeDialers,
	nd *nodeDialer,
	staticKP *crypto.Keypair,
	socksProxy *proxy.SOCKS5Server,
	socksErr <-chan error,
	try int,
) attemptEnd {
	conn, backend, err := nd.fb.Dial(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return attemptEnd{done: true}
		}
		c.logger.Warn("reconnect: transport dial failed",
			"node", nd.node.Name, "err", err, "attempt", try)
		c.emitError(fmt.Errorf("transport dial: %w", err))
		return attemptEnd{nodeDown: true}
	}
	label := backend.Label
	c.emit(Event{
		Type: EventTransportSwitch, Transport: label,
		Remote: conn.RemoteAddr().String(),
	})
	c.logger.Info("transport connected",
		"transport", label, "remote", conn.RemoteAddr().String(), "attempt", try)

	established, err := Handshake(ctx, conn, staticKP, nd.serverPub, c.handshakeTimeout, c.device.Load())
	timedOut := errors.Is(err, ErrHandshakeTimeout)
	if timedOut {
		// The transport let the connection through and then carried
		// nothing: try the others first next time.
		nd.fb.HoldBack(backend)
		err = fmt.Errorf("no answer from the server over %s in %s", label, c.handshakeTimeout)
	}
	if err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return attemptEnd{done: true}
		}
		c.logger.Warn("reconnect: handshake failed", "node", nd.node.Name, "err", err)
		c.emitError(fmt.Errorf("handshake: %w", err))
		return attemptEnd{nodeDown: timedOut}
	}
	nodes.connected(ctx, nd)
	return c.runSession(ctx, nodes.picker, nd, conn, backend, established, socksProxy, socksErr)
}

// runSession runs the session established over conn until it dies,
// the SOCKS5 listener fails or ctx ends, asking the node for its state
// and directory meanwhile (helloLoop), which go to picker.
func (c *Client) runSession(
	ctx context.Context,
	picker *NodePicker,
	nd *nodeDialer,
	conn transport.Conn,
	backend transport.Backend,
	established *session.Established,
	socksProxy *proxy.SOCKS5Server,
	socksErr <-chan error,
) attemptEnd {
	label := backend.Label
	// Backoff is NOT reset here: a server that completes the Noise
	// handshake and then drops us (unknown key, quota, overload)
	// would otherwise be hammered in a tight loop. It resets only
	// once a session has proven healthy (see stableSession below).
	sessStart := time.Now()
	c.logger.Info("session established")
	// What the server denies goes direct from the session's first
	// flow on.
	c.router.Load().SetRequired(requiredRules(established.DenyPolicy, c.logger))
	c.emit(Event{
		Type: EventConnected, Transport: label,
		Remote: conn.RemoteAddr().String(),
	})

	sess := c.newSession(conn, established)
	// Hot-swap into the SOCKS5 listener so new accepts use the
	// fresh session immediately.
	socksProxy.SetSession(sess)
	c.limited.Store(false)
	if !c.removed.Load() {
		c.woken() // a wake meant for the session before
	}
	c.setSession(sess, conn, label)
	c.logger.Info("transport cipher", "cipher", sess.Cipher().String(),
		"aes_gcm_mb_s", crypto.AESGCMThroughput())
	c.logSocketBuffers(ctx)

	runErr := make(chan error, 1)
	go func() { runErr <- sess.Run() }()
	stopHello := c.startHello(ctx, sess, nd, picker)
	defer stopHello()

	// Each branch stops the hellos first, so no event of this session
	// follows its EventDisconnected.
	select {
	case err := <-runErr:
		stopHello()
		c.endSession(sess, conn, label)
		return c.sessionDied(nd, backend, sess, err, time.Since(sessStart))
	case <-c.wake:
		stopHello()
		c.endSession(sess, conn, label)
		if c.removed.Load() {
			c.logger.Info("this device was removed, stopping")
			return attemptEnd{done: true}
		}
		c.logger.Info("a device slot is free, reconnecting")
		return attemptEnd{again: true}
	case err := <-socksErr:
		c.setSession(nil, nil, "")
		_ = sess.Close()
		_ = conn.Close()
		if err != nil {
			return attemptEnd{done: true, err: c.fail("socks5", err)}
		}
		return attemptEnd{done: true}
	case <-ctx.Done():
		stopHello()
		c.setSession(nil, nil, "")
		_ = sess.Close()
		_ = conn.Close()
		c.emit(Event{Type: EventDisconnected, Transport: label})
		return attemptEnd{done: true}
	}
}

// endSession takes down sess, carried by conn over the transport named
// label, before the client reconnects.
func (c *Client) endSession(sess *session.Session, conn transport.Conn, label string) {
	c.setSession(nil, nil, "")
	c.reconnects.Add(1)
	_ = sess.Close()
	_ = conn.Close()
	c.emit(Event{Type: EventDisconnected, Transport: label})
}

// sessionDied says how the client goes on after sess, which lived for
// lived, died with err. A session that dies before it proves stable counts
// against its node, so the next attempt goes to another: the path stopped
// carrying it, or the node hung up, as one that no longer knows the user
// does right after the handshake. A limited session counts against no node.
func (c *Client) sessionDied(nd *nodeDialer, backend transport.Backend, sess *session.Session, err error, lived time.Duration) attemptEnd {
	if c.removed.Load() {
		c.logger.Info("this device was removed, stopping")
		return attemptEnd{done: true}
	}
	end := attemptEnd{stable: lived >= stableSession, again: c.woken()}
	if cause := sess.CloseCause(); cause != nil {
		err = cause
	}
	if !end.stable && !c.limited.Load() {
		end.nodeDown = true
		if Froze(err) {
			// The path stopped carrying this transport soon after it
			// connected; the next race tries the others first.
			nd.fb.HoldBack(backend)
		}
	}
	if hint := diagnoseDeath(err, sess.BytesReceived(), lived); hint != "" {
		c.logger.Warn(hint)
		c.emit(Event{Type: EventError, Transport: backend.Label, Message: hint})
	}
	if err != nil {
		c.logger.Warn("session died, reconnecting", "err", err)
	} else {
		// Clean close by the peer. Right after the handshake
		// this usually means the server rejected our key.
		c.logger.Warn("session closed by server, reconnecting",
			"lived", lived.Round(time.Millisecond))
	}
	return end
}

// newSession wraps conn, established, in a client session shaped by the
// configured mimicry profile.
func (c *Client) newSession(conn transport.Conn, established *session.Established) *session.Session {
	var shaper session.Shaper
	if mp := mimicry.Profile(c.cfg.Mimicry); mp != mimicry.ProfileNone {
		shaper = mimicry.New(mp, 0)
	}
	return session.New(session.NewSecureChannel(conn, established), session.Options{
		Role:            session.RoleClient,
		Logger:          c.logger,
		Shaper:          shaper,
		RecvBudget:      c.recvBudget,
		MaxStreamWindow: c.recvBudget / 2,
	})
}

// tcpBlockSuspect is the received-bytes ceiling under which a stalled
// session is attributed to the TSPU "16-20 KB" TCP block.
const tcpBlockSuspect = 64 * 1024

// diagnoseDeath turns a session death into an actionable hint for the
// user, or "" when there is nothing specific to say.
func diagnoseDeath(err error, received int64, lived time.Duration) string {
	if !Froze(err) {
		return ""
	}
	if received <= tcpBlockSuspect {
		return fmt.Sprintf("connection froze after %d KB: this looks like the TSPU \"16-20 KB\" block "+
			"of the server's IP/ASN (common for Hetzner, OVH, AWS, DigitalOcean). Move the server to a "+
			"provider/ASN that is not blocked, put a Russian bridge node in front of it, or try another "+
			"transport (QUIC / WSS through a CDN)", received/1024)
	}
	return fmt.Sprintf("connection froze after %s (%d KB received): the path stopped passing traffic, "+
		"reconnecting", lived.Round(time.Second), received/1024)
}

// Froze reports whether a session died because the path went silent,
// as opposed to an error or a close either side chose. A session that
// froze soon after it connected should have its transport held back.
func Froze(err error) bool {
	return errors.Is(err, session.ErrStalled) || errors.Is(err, session.ErrKeepAliveTimeout)
}

// stableSession is how long a session must survive before its loss
// resets the reconnect backoff to the minimum.
const stableSession = 30 * time.Second

// nextBackoff doubles the current delay up to a cap. A small jitter
// would be nicer (avoid thundering-herd reconnects across clients
// when a server reboots) but keep it deterministic for now.
func nextBackoff(cur, max time.Duration) time.Duration {
	next := cur * 2
	if next > max {
		next = max
	}
	return next
}

// pause waits d before the next attempt, less when a freed device slot
// or this device's removal wakes the loop. It returns false if ctx ends
// first, which ends the loop.
func (c *Client) pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-c.wake:
	case <-ctx.Done():
		return false
	}
	return true
}
