// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package realitytr

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"net"
	"sync/atomic"
	"time"

	utls "github.com/refraction-networking/utls"

	"github.com/redstone-md/veil/core/internal/transport"
)

// dialTimeout caps the TCP + TLS handshake duration.
const dialTimeout = 20 * time.Second

// DialConfig parameterises a Reality client dial.
type DialConfig struct {
	// Secret is the per-deployment auth secret. Both peers derive
	// it identically from the server's static Noise XK public key
	// via DeriveAuthSecret.
	Secret []byte

	// SNI is the host name placed in the TLS ClientHello. It MUST
	// match TargetSNI on the server (and SHOULD be a real domain
	// the server-side splice path can reach, otherwise probes will
	// see TCP RST instead of a plausible response).
	SNI string

	// Fingerprint selects the uTLS browser preset for the
	// ClientHello. An empty value defaults to HelloChrome_Auto.
	Fingerprint utls.ClientHelloID

	// Rotate, when set, picks a realistic browser preset at random
	// for every dial (ignoring Fingerprint), so a single blocked
	// fingerprint cannot take every connection down.
	Rotate bool
}

// rotatePresets are the ClientHellos Rotate chooses from. Fully
// randomised hellos are deliberately absent: a large share of them
// offer no TLS 1.3, which the Reality server requires (in TLS 1.2 the
// certificate would be visible on the wire).
var rotatePresets = []utls.ClientHelloID{
	utls.HelloChrome_Auto, utls.HelloFirefox_Auto, utls.HelloSafari_Auto,
	utls.HelloEdge_Auto, utls.HelloIOS_Auto,
}

// Dial opens a Reality session to addr (host:port) on the server.
func Dial(ctx context.Context, addr string, cfg DialConfig) (transport.Conn, error) {
	if cfg.SNI == "" {
		return nil, errors.New("realitytr: SNI is required")
	}
	if len(cfg.Secret) < 16 {
		return nil, ErrAuthShortSecret
	}

	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	d := &net.Dialer{Timeout: dialTimeout}
	tcp, err := d.DialContext(dialCtx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("realitytr: tcp dial: %w", err)
	}

	hello := cfg.Fingerprint
	if cfg.Rotate {
		hello = rotatePresets[mrand.IntN(len(rotatePresets))]
	}
	if hello == (utls.ClientHelloID{}) {
		hello = utls.HelloChrome_Auto
	}

	// Chain validation is skipped (Noise XK is the trust anchor), but
	// the leaf must carry the serial our server derives from the
	// shared secret. Anything else means the handshake was relayed to
	// the real site — TSPU "active spoofing". We must not error out
	// here (a bad_certificate alert is itself a tell); instead the
	// handshake completes and we behave like a browser below.
	var spoofed atomic.Bool
	uCfg := &utls.Config{
		ServerName:         cfg.SNI,
		InsecureSkipVerify: true, // Noise XK is the real anchor
		MinVersion:         utls.VersionTLS12,
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if !verifyBinding(cfg.Secret, raw) {
				spoofed.Store(true)
			}
			return nil
		},
	}
	cork := &corkConn{Conn: tcp}
	uConn := utls.UClient(cork, uCfg, hello)

	// Build the browser-shaped Hello with a zeroed 32-octet
	// SessionId, hash it, and patch the auth tag (bound to that hash,
	// i.e. to this exact hello) into the marshalled bytes.
	if err := uConn.BuildHandshakeState(); err != nil {
		_ = tcp.Close()
		return nil, fmt.Errorf("realitytr: build hello: %w", err)
	}
	hs := uConn.HandshakeState.Hello
	hs.SessionId = make([]byte, SessionIDSize)
	if err := uConn.MarshalClientHello(); err != nil {
		_ = tcp.Close()
		return nil, fmt.Errorf("realitytr: marshal hello: %w", err)
	}
	h, ok := HashHello(hs.Raw)
	if !ok {
		_ = tcp.Close()
		return nil, errors.New("realitytr: unexpected ClientHello layout")
	}
	sessionID, err := BuildBoundSessionID(cfg.Secret, h)
	if err != nil {
		_ = tcp.Close()
		return nil, err
	}
	copy(hs.SessionId, sessionID)
	copy(hs.Raw[4+2+32+1:], sessionID)

	if err := uConn.HandshakeContext(dialCtx); err != nil {
		_ = tcp.Close()
		return nil, fmt.Errorf("realitytr: tls handshake: %w", err)
	}
	if spoofed.Load() {
		// Look like what the ClientHello claimed to be: a browser
		// fetching the page. Then give up on this connection.
		browseLikeAClient(alpnConn{uConn}, cfg.SNI)
		_ = tcp.Close()
		return nil, ErrSpoofed
	}
	return &realityClientConn{UConn: uConn, raw: tcp, cork: cork}, nil
}

// realityClientConn is the transport.Conn returned to callers.
type realityClientConn struct {
	*utls.UConn
	raw  net.Conn
	cork *corkConn
}

func (c *realityClientConn) Write(p []byte) (int, error) {
	return corkedWrite(c.cork, c.UConn.Write, p)
}

func (c *realityClientConn) RemoteAddr() net.Addr { return c.raw.RemoteAddr() }
func (c *realityClientConn) LocalAddr() net.Addr  { return c.raw.LocalAddr() }

// Dialer adapts the package-level Dial function into the
// transport.Dialer interface.
type Dialer struct {
	Config DialConfig
}

// NewDialer returns a Dialer that calls Dial with cfg.
func NewDialer(cfg DialConfig) *Dialer { return &Dialer{Config: cfg} }

// Dial satisfies transport.Dialer.
func (d *Dialer) Dial(ctx context.Context, addr string) (transport.Conn, error) {
	return Dial(ctx, addr, d.Config)
}

// alpnConn exposes the negotiated ALPN to browseLikeAClient.
type alpnConn struct{ *utls.UConn }

func (a alpnConn) ConnectionStateALPN() string { return a.ConnectionState().NegotiatedProtocol }
