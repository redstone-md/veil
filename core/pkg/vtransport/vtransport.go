// Package vtransport is Veil's public transport facade. It re-exports
// the DPI-resistant Reality bearer (uTLS Chrome-fingerprint ClientHello
// with an HMAC auth tag stuffed in the TLS SessionID, plus probe
// splicing to a real origin) so that external modules can front their
// own protocol with it.
//
// The implementation stays in core/internal/transport; this package is
// a stable re-export surface only. A dialed/accepted Conn is the raw
// post-TLS byte stream — callers run whatever protocol they like inside
// it (e.g. Moss runs its own Noise handshake over the Reality tunnel).
//
// Deriving the auth secret from the server's static public key
// (DeriveAuthSecret) means a client that already holds a server's
// descriptor can authenticate without any additional shared secret.
package vtransport

import (
	"context"

	"github.com/redstone-md/veil/core/internal/transport"
	"github.com/redstone-md/veil/core/internal/transport/realitytr"
)

// Conn is a duplex byte-stream produced by a bearer. Concrete
// implementations also satisfy net.Conn; callers that need deadlines
// type-assert to net.Conn.
type Conn = transport.Conn

// Listener accepts inbound authenticated Reality connections. Probe
// traffic (no valid auth tag) is spliced to the real origin and never
// surfaces here.
type Listener = realitytr.Listener

// Dialer initiates outbound Reality connections.
type Dialer = realitytr.Dialer

// DialConfig parameterises a Reality client dial. Secret is typically
// derived from the server's static public key via DeriveAuthSecret; SNI
// must match the server's TargetSNI; Fingerprint defaults to
// HelloChrome_Auto when zero.
type DialConfig = realitytr.DialConfig

// ListenConfig parameterises a Reality listener. TargetSNI is required
// (the cover domain); TargetAddr defaults to "<TargetSNI>:443".
type ListenConfig = realitytr.ListenConfig

// Auth tag / secret sizes.
const (
	SessionIDSize  = realitytr.SessionIDSize
	AuthSecretSize = realitytr.AuthSecretSize
)

// Dial opens a Reality session to addr (host:port). The returned Conn
// is the raw post-TLS stream, ready for the caller's own protocol.
func Dial(ctx context.Context, addr string, cfg DialConfig) (Conn, error) {
	return realitytr.Dial(ctx, addr, cfg)
}

// NewDialer returns a Dialer bound to cfg.
func NewDialer(cfg DialConfig) *Dialer { return realitytr.NewDialer(cfg) }

// Listen binds a Reality listener on cfg.Addr.
func Listen(cfg ListenConfig) (*Listener, error) { return realitytr.Listen(cfg) }

// DeriveAuthSecret produces the per-deployment auth secret from the
// server's long-term static public key. Both sides hold that key, so no
// extra shared secret is required.
func DeriveAuthSecret(serverStaticPub []byte) ([]byte, error) {
	return realitytr.DeriveAuthSecret(serverStaticPub)
}

// BuildAuthSessionID returns a v1 SessionID, which is not bound to the
// ClientHello.
//
// Deprecated: servers with require_bound_auth refuse it. Callers that
// drive the ClientHello themselves should marshal it with a zeroed
// 32-octet SessionID, hash it with HashHello and use
// BuildBoundSessionID.
func BuildAuthSessionID(secret []byte) ([]byte, error) {
	return realitytr.BuildAuthSessionID(secret) //nolint:staticcheck // deprecated wrapper of a deprecated function
}

// HashHello returns the binding hash of a ClientHello handshake message
// (see BuildBoundSessionID).
func HashHello(msg []byte) ([32]byte, bool) { return realitytr.HashHello(msg) }

// BuildBoundSessionID returns a SessionID whose auth tag is bound to
// the ClientHello with hash helloHash; patch it into the hello's
// SessionID bytes.
func BuildBoundSessionID(secret []byte, helloHash [32]byte) ([]byte, error) {
	return realitytr.BuildBoundSessionID(secret, helloHash)
}
