// Package quictr implements the QUIC transport adapter for VWP/1.
//
// At the v0 stage this is a thin wrapper around quic-go that gives
// us a single bidirectional stream per session over QUIC, suitable
// for prototyping the Noise XK handshake and basic session traffic.
//
// Production-grade behaviour (uTLS-injected fingerprints, ALPN
// pinning, real certificate management) is layered on in subsequent
// phases.
package quictr

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/redstone-md/veil/core/internal/transport"
)

// ALPN is the application-layer protocol identifier used during the
// QUIC handshake. It is set to a generic HTTP/3 token to blend in
// with normal web traffic on the wire; the inner application layer
// is VWP/1, not HTTP.
const ALPN = "h3"

// quicConn adapts a quic-go stream into a transport.Conn.
type quicConn struct {
	stream *quic.Stream
	conn   *quic.Conn
}

func (q *quicConn) Read(p []byte) (int, error)  { return q.stream.Read(p) }
func (q *quicConn) Write(p []byte) (int, error) { return q.stream.Write(p) }

// Close sends a stream FIN and then tears down the underlying QUIC
// connection. We give the peer a brief grace period to drain any
// in-flight stream data before issuing CONNECTION_CLOSE; without
// this, a peer that is still reading our final write tends to
// surface a confusing "Application error 0x0 (remote)" instead of
// a clean io.EOF.
//
// This grace is a v0 expedient and will go away in Phase 1 once
// the session layer owns its own framed FIN signalling.
func (q *quicConn) Close() error {
	_ = q.stream.Close()
	// Give the FIN a moment to reach the peer before tearing the
	// connection down, but don't make the caller (a reconnect loop,
	// a server shutting a session) wait for it.
	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = q.conn.CloseWithError(0, "")
	}()
	return nil
}

func (q *quicConn) LocalAddr() net.Addr  { return q.conn.LocalAddr() }
func (q *quicConn) RemoteAddr() net.Addr { return q.conn.RemoteAddr() }

// PathStats reports quic-go's view of the path; it does not expose its
// congestion window.
func (q *quicConn) PathStats() (transport.PathStats, bool) {
	s := q.conn.ConnectionStats()
	return transport.PathStats{
		SRTT:         s.SmoothedRTT,
		RTTVar:       s.MeanDeviation,
		RetransBytes: s.BytesLost,
		RecvBytes:    s.BytesReceived,
	}, true
}

// Listener accepts inbound QUIC connections.
type Listener struct {
	ln      *quic.Listener
	accepts chan transport.Conn
	dead    chan struct{} // closed when the accept loop has failed
	err     error         // set before dead is closed
	closed  chan struct{}
	once    sync.Once
}

// streamAcceptTimeout bounds how long a fresh QUIC connection may
// take to open its session stream. Connections are vetted in their
// own goroutines, so a client that handshakes and then stalls (or a
// scanner) can no longer block — or, by returning an error, stop —
// the accept loop for everybody else.
const streamAcceptTimeout = 10 * time.Second

// Listen binds a QUIC listener on addr (e.g. "0.0.0.0:18443") using
// an ephemeral self-signed certificate.
func Listen(addr string) (*Listener, error) {
	tlsCfg, err := selfSignedTLSConfig()
	if err != nil {
		return nil, err
	}
	ln, err := quic.ListenAddr(addr, tlsCfg, defaultQUICConfig())
	if err != nil {
		return nil, fmt.Errorf("quic listen: %w", err)
	}
	l := &Listener{
		ln:      ln,
		accepts: make(chan transport.Conn, 16),
		dead:    make(chan struct{}),
		closed:  make(chan struct{}),
	}
	go l.acceptLoop()
	return l, nil
}

func (l *Listener) acceptLoop() {
	for {
		conn, err := l.ln.Accept(context.Background())
		if err != nil {
			// Sticky: every later Accept reports it, so callers that
			// retry don't block forever on a dead listener.
			l.err = fmt.Errorf("quic accept: %w", err)
			close(l.dead)
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), streamAcceptTimeout)
			defer cancel()
			stream, err := conn.AcceptStream(ctx)
			if err != nil {
				_ = conn.CloseWithError(0, "no stream")
				return
			}
			select {
			case l.accepts <- &quicConn{stream: stream, conn: conn}:
			case <-l.closed:
				_ = conn.CloseWithError(0, "")
			}
		}()
	}
}

// Accept blocks until the next session stream is ready.
func (l *Listener) Accept(ctx context.Context) (transport.Conn, error) {
	select {
	case c := <-l.accepts:
		return c, nil
	case <-l.dead:
		return nil, l.err
	case <-l.closed:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *Listener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return l.ln.Close()
}

// Dialer initiates outbound QUIC connections.
//
// In the v0 prototype, server certificates are not verified; this
// is appropriate because authentication is performed at the
// Noise XK layer above. Reality / proper-cert modes are added in
// later phases.
type Dialer struct{}

// NewDialer returns a configured QUIC dialer.
func NewDialer() *Dialer { return &Dialer{} }

// Dial opens a QUIC connection to addr and starts the first
// bidirectional stream.
func (d *Dialer) Dial(ctx context.Context, addr string) (transport.Conn, error) {
	tlsCfg := &tls.Config{
		InsecureSkipVerify: true,
		NextProtos:         []string{ALPN},
		MinVersion:         tls.VersionTLS13,
	}
	conn, err := quic.DialAddr(ctx, addr, tlsCfg, defaultQUICConfig())
	if err != nil {
		return nil, fmt.Errorf("quic dial: %w", err)
	}
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		_ = conn.CloseWithError(0, "no stream")
		return nil, fmt.Errorf("quic open stream: %w", err)
	}
	return &quicConn{stream: stream, conn: conn}, nil
}

func defaultQUICConfig() *quic.Config {
	return &quic.Config{
		// One QUIC stream carries the whole multiplexed session, so
		// its flow-control window is the session's BDP ceiling.
		// quic-go auto-tunes from its default initial windows up to
		// these maxima only while the window is actually the
		// bottleneck. (Raising the *initial* windows measurably
		// increased small-message latency without helping
		// throughput, so they stay at quic-go's defaults.)
		MaxStreamReceiveWindow:     16 << 20,
		MaxConnectionReceiveWindow: 24 << 20,
		MaxIdleTimeout:             90 * time.Second,
		MaxIncomingStreams:         1024,
		MaxIncomingUniStreams:      0,
		KeepAlivePeriod:            15 * time.Second,
		Allow0RTT:                  false,
	}
}

// selfSignedTLSConfig produces a one-shot, in-memory self-signed
// certificate and a TLS config suitable only for prototype use.
//
// The certificate is regenerated on every Listen call; clients in
// the v0 prototype skip verification because the authentication
// anchor is the Noise XK layer, not the TLS PKI.
func selfSignedTLSConfig() (*tls.Config, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("ecdsa generate: %w", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "veil-prototype"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &priv.PublicKey, priv)
	if err != nil {
		return nil, fmt.Errorf("x509 create: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, fmt.Errorf("marshal ec key: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("x509 keypair: %w", err)
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{ALPN},
		MinVersion:   tls.VersionTLS13,
	}, nil
}
