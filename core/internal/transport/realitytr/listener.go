// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package realitytr

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/transport"
)

// ListenConfig parameterises a Reality listener.
type ListenConfig struct {
	// Addr is the host:port the listener binds (TCP).
	Addr string

	// Secret is the per-deployment auth secret (typically derived
	// from the server's static Noise XK public key via
	// DeriveAuthSecret).
	Secret []byte

	// ExtraSecrets are further accepted auth secrets. A bridge in
	// tunnel mode lists the secrets derived from each exit's key, so
	// it can tell which exit a client is headed for; Accept reports
	// the matched index through SecretIndex (0 = Secret, i+1 =
	// ExtraSecrets[i]).
	ExtraSecrets [][]byte

	// TargetSNI is the real host name probes will appear to be
	// connecting to. Reality forges a certificate matching this
	// SNI for clients that pass auth and proxies to TargetAddr
	// for everyone else.
	TargetSNI string

	// TargetAddr is the host:port to splice probe / unauthorised
	// connections to. Defaults to "<TargetSNI>:443" when empty.
	TargetAddr string

	// Dialer connects to TargetAddr, for probe splices and for measuring
	// the target's certificate; nil means a plain dialer. Its Timeout
	// defaults to 10s. A target the node's operator does not choose
	// needs one whose Control refuses addresses of the node itself and
	// its networks on every connection, since the name may be pointed
	// there after it was checked.
	Dialer *net.Dialer

	// Logger receives operational events (auth misses leading to
	// splice, dial failures, etc). Nil means slog.Default().
	Logger *slog.Logger
}

// targetDialTimeout bounds connecting to the target.
const targetDialTimeout = 10 * time.Second

// Listener accepts inbound Reality connections, returning only those
// that carried a valid auth tag. Probe traffic is silently spliced
// to the real target and never surfaces to Accept callers.
type Listener struct {
	cfg       ListenConfig
	tcpLn     net.Listener
	verifiers []*Verifier
	tlsCfgs   []*tls.Config
	target    *net.Dialer
	logger    *slog.Logger

	accepts chan transport.Conn
	closed  chan struct{}
	once    sync.Once
}

// Listen binds the configured address.
func Listen(cfg ListenConfig) (*Listener, error) {
	if cfg.TargetSNI == "" {
		return nil, errors.New("realitytr: TargetSNI is required")
	}
	if cfg.TargetAddr == "" {
		cfg.TargetAddr = cfg.TargetSNI + ":443"
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	var target net.Dialer
	if cfg.Dialer != nil {
		target = *cfg.Dialer
	}
	if target.Timeout == 0 {
		target.Timeout = targetDialTimeout
	}
	if len(cfg.Secret) < 16 {
		return nil, ErrAuthShortSecret
	}

	tcpLn, err := transport.Listen(cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("realitytr: tcp listen: %w", err)
	}
	secrets := append([][]byte{cfg.Secret}, cfg.ExtraSecrets...)
	for _, sec := range secrets {
		if len(sec) < 16 {
			_ = tcpLn.Close()
			return nil, ErrAuthShortSecret
		}
	}
	// Certificates for authenticated clients (one per secret): start
	// with a generic RSA-2048-chain-sized one, then re-forge them in
	// the real target's shape once a background probe completes.
	forged, err := newForgedCert(cfg.TargetSNI, secrets)
	if err != nil {
		_ = tcpLn.Close()
		return nil, err
	}
	go forged.matchTarget(&target, cfg.TargetAddr, cfg.TargetSNI, cfg.Logger.Info)
	verifiers := make([]*Verifier, len(secrets))
	tlsCfgs := make([]*tls.Config, len(secrets))
	for i, sec := range secrets {
		verifiers[i] = NewVerifier(sec)
		tlsCfgs[i] = forged.tlsConfig(i)
	}

	l := &Listener{
		cfg:       cfg,
		tcpLn:     tcpLn,
		verifiers: verifiers,
		tlsCfgs:   tlsCfgs,
		target:    &target,
		logger:    cfg.Logger,
		accepts:   make(chan transport.Conn, 16),
		closed:    make(chan struct{}),
	}

	go l.acceptLoop()
	return l, nil
}

// Accept blocks until the next authenticated client arrives.
func (l *Listener) Accept(ctx context.Context) (transport.Conn, error) {
	select {
	case c := <-l.accepts:
		return c, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

// Close shuts the listener down. Already-spliced connections continue
// to run to completion in their own goroutines.
func (l *Listener) Close() error {
	var err error
	l.once.Do(func() {
		close(l.closed)
		err = l.tcpLn.Close()
	})
	return err
}

func (l *Listener) acceptLoop() {
	backoff := 5 * time.Millisecond
	for {
		raw, err := l.tcpLn.Accept()
		if err != nil {
			select {
			case <-l.closed:
				return
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// Transient (EMFILE under a connection flood, ...): back
			// off and keep serving instead of silently going deaf.
			l.logger.Warn("realitytr accept", "err", err, "backoff", backoff)
			time.Sleep(backoff)
			backoff = min(backoff*2, time.Second)
			continue
		}
		backoff = 5 * time.Millisecond
		if tc, ok := raw.(*net.TCPConn); ok {
			_ = tc.SetKeepAlive(true)
			_ = tc.SetKeepAlivePeriod(30 * time.Second)
		}
		go l.handle(raw)
	}
}

func (l *Listener) handle(raw net.Conn) {
	_ = raw.SetDeadline(time.Now().Add(20 * time.Second))
	br := bufio.NewReaderSize(raw, 16*1024)
	hello, helloRaw, err := ParseClientHello(br)

	idx := -1
	if err == nil {
		for i, v := range l.verifiers {
			if v.Verify(hello.SessionID) == nil {
				idx = i
				break
			}
		}
	}
	switch {
	case idx >= 0:
		// Genuine Veil client. Drain anything bufio buffered
		// beyond the ClientHello so the TLS handshake reads it.
		l.upgrade(raw, br, hello, helloRaw, idx)
	default:
		if err != nil {
			l.logger.Debug("reality probe / parse miss",
				"err", err, "remote", raw.RemoteAddr().String())
		} else {
			l.logger.Debug("reality auth miss",
				"sni", hello.SNI, "remote", raw.RemoteAddr().String())
		}
		l.splice(raw, br, helloRaw)
	}
}

// upgrade clears the deadline, hands the connection to crypto/tls
// (with the prepended ClientHello bytes restored), waits for the TLS
// handshake to complete, and forwards the result to Accept.
func (l *Listener) upgrade(raw net.Conn, br *bufio.Reader, hello *HelloInfo, helloRaw []byte, idx int) {
	_ = raw.SetDeadline(time.Time{})
	prefixed := &prependConn{
		Conn:   raw,
		prefix: append(append([]byte(nil), helloRaw...), drainBuffered(br)...),
	}
	cork := &corkConn{Conn: prefixed}
	tlsConn := tls.Server(cork, l.tlsCfgs[idx])
	hsCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	err := tlsConn.HandshakeContext(hsCtx)
	cancel()
	if err != nil {
		l.logger.Warn("reality tls handshake failed",
			"sni", hello.SNI, "remote", raw.RemoteAddr().String(), "err", err)
		_ = raw.Close()
		return
	}
	wrapped := &realityConn{Conn: tlsConn, raw: raw, cork: cork, secretIdx: idx}
	select {
	case l.accepts <- wrapped:
		l.logger.Debug("reality client accepted",
			"sni", hello.SNI, "remote", raw.RemoteAddr().String())
	case <-l.closed:
		_ = wrapped.Close()
	}
}

// splice pipes probe traffic to the real target. Failures to dial
// the target collapse the probe with a TCP RST, which is
// indistinguishable from a real backend that is briefly unhealthy.
func (l *Listener) splice(raw net.Conn, br *bufio.Reader, helloRaw []byte) {
	_ = raw.SetDeadline(time.Time{})
	defer raw.Close()

	target, err := l.target.Dial("tcp", l.cfg.TargetAddr)
	if err != nil {
		l.logger.Warn("reality splice dial failed",
			"target", l.cfg.TargetAddr, "err", err)
		return
	}
	defer target.Close()

	// Replay the ClientHello bytes (and anything else bufio happened
	// to read) verbatim so the target completes its real TLS
	// handshake with the probe.
	if len(helloRaw) > 0 {
		if _, err := target.Write(helloRaw); err != nil {
			return
		}
	}
	leftover := drainBuffered(br)
	if len(leftover) > 0 {
		if _, err := target.Write(leftover); err != nil {
			return
		}
	}

	pipeBoth(raw, target)
}

func drainBuffered(br *bufio.Reader) []byte {
	n := br.Buffered()
	if n == 0 {
		return nil
	}
	buf, _ := br.Peek(n)
	out := append([]byte(nil), buf...)
	_, _ = br.Discard(n)
	return out
}

func pipeBoth(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(a, b); halfClose(a) }()
	go func() { defer wg.Done(); _, _ = io.Copy(b, a); halfClose(b) }()
	wg.Wait()
}

func halfClose(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
}

// prependConn is a net.Conn whose Reads return prefix bytes before
// delegating to the underlying connection. Used so crypto/tls can
// process the ClientHello we already consumed off the wire.
type prependConn struct {
	net.Conn
	prefix []byte
}

func (p *prependConn) Read(b []byte) (int, error) {
	if len(p.prefix) > 0 {
		n := copy(b, p.prefix)
		p.prefix = p.prefix[n:]
		return n, nil
	}
	return p.Conn.Read(b)
}

// realityConn is the transport.Conn handed out by Accept.
type realityConn struct {
	net.Conn  // *tls.Conn
	raw       net.Conn
	cork      *corkConn
	secretIdx int
}

// SecretIndex reports which auth secret the client presented: 0 for
// ListenConfig.Secret, i+1 for ExtraSecrets[i].
func (c *realityConn) SecretIndex() int { return c.secretIdx }

func (c *realityConn) Write(p []byte) (int, error) { return corkedWrite(c.cork, c.Conn.Write, p) }

func (c *realityConn) RemoteAddr() net.Addr { return c.raw.RemoteAddr() }
func (c *realityConn) LocalAddr() net.Addr  { return c.raw.LocalAddr() }
