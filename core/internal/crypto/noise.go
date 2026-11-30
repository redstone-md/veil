// Package crypto wraps the Noise Protocol Framework with the
// parameters chosen by VWP/1: Noise_XK_25519_ChaChaPoly_BLAKE2s.
//
// This package owns key generation, on-disk key persistence, and
// the handshake state machine. It exposes a small surface that the
// transport adapters use to authenticate and establish AEAD sessions.
package crypto

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/flynn/noise"
)

// Prologue is the value mixed into every Noise handshake to bind it
// to this protocol version. The format is "VWP/1" || protocol_id.
//
// See docs/PROTOCOL.md §3.2.
var Prologue = []byte{'V', 'W', 'P', '/', '1', 0x01}

// CipherSuite is the fixed Noise cipher suite for VWP/1.
var CipherSuite = noise.NewCipherSuite(
	noise.DH25519,
	noise.CipherChaChaPoly,
	noise.HashBLAKE2s,
)

// Keypair is a Noise X25519 long-term static keypair.
type Keypair struct {
	Private []byte
	Public  []byte
}

// GenerateKeypair returns a fresh X25519 keypair sourced from
// crypto/rand.
func GenerateKeypair() (*Keypair, error) {
	dh := CipherSuite.GenerateKeypair
	kp, err := dh(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate keypair: %w", err)
	}
	return &Keypair{Private: kp.Private, Public: kp.Public}, nil
}

// KeypairFromPrivate reconstructs a full Noise XK keypair from a
// raw 32-byte X25519 private key. Used by the inline-key client
// path (StaticKeyInlineB64) where the public half has to be derived
// on the fly rather than read from a sibling file.
func KeypairFromPrivate(priv []byte) (*Keypair, error) {
	if len(priv) != 32 {
		return nil, fmt.Errorf("private key must be 32 bytes, got %d", len(priv))
	}
	curve := ecdh.X25519()
	pk, err := curve.NewPrivateKey(priv)
	if err != nil {
		return nil, fmt.Errorf("derive public key: %w", err)
	}
	return &Keypair{
		Private: append([]byte(nil), priv...),
		Public:  pk.PublicKey().Bytes(),
	}, nil
}

// LoadOrCreateKeypair reads a keypair from path. If the file does
// not exist, a new keypair is generated and written. The file format
// is two base64 lines: private then public.
func LoadOrCreateKeypair(path string) (*Keypair, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		kp, gerr := GenerateKeypair()
		if gerr != nil {
			return nil, gerr
		}
		werr := writeKeypair(path, kp)
		if errors.Is(werr, os.ErrExist) {
			// Another process created it between our read and write:
			// use theirs rather than clobbering it.
			return LoadOrCreateKeypair(path)
		}
		if werr != nil {
			return nil, werr
		}
		return kp, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read keypair: %w", err)
	}
	if st, serr := os.Stat(path); serr == nil && st.Mode().Perm()&0o077 != 0 {
		slog.Warn("private key file is readable by other users; run chmod 600",
			"path", path, "mode", st.Mode().Perm().String())
	}
	return parseKeypair(data)
}

// writeKeypair creates the key file exclusively (O_EXCL: never follows
// or overwrites an existing file or symlink) with owner-only access.
func writeKeypair(path string, kp *Keypair) error {
	body := base64.StdEncoding.EncodeToString(kp.Private) + "\n" +
		base64.StdEncoding.EncodeToString(kp.Public) + "\n"
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("write keypair: %w", err)
	}
	if _, err := f.WriteString(body); err != nil {
		_ = f.Close()
		return fmt.Errorf("write keypair: %w", err)
	}
	return f.Close()
}

// parseKeypair reads "private\npublic\n" (base64). The public half is
// re-derived from the private key and must match the stored one, so a
// truncated or hand-edited file cannot yield an inconsistent identity.
func parseKeypair(data []byte) (*Keypair, error) {
	var priv64, pub64 string
	if _, err := fmt.Sscanf(string(data), "%s\n%s\n", &priv64, &pub64); err != nil {
		return nil, fmt.Errorf("parse keypair: %w", err)
	}
	priv, err := base64.StdEncoding.DecodeString(priv64)
	if err != nil {
		return nil, fmt.Errorf("decode private key: %w", err)
	}
	pub, err := base64.StdEncoding.DecodeString(pub64)
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	kp, err := KeypairFromPrivate(priv)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(kp.Public, pub) {
		return nil, errors.New("keypair: public key does not match the private key")
	}
	return kp, nil
}

// HandshakeRole identifies which side of a Noise XK handshake the
// caller is performing.
type HandshakeRole int

const (
	// RoleInitiator is the client side. It knows the responder's
	// static public key in advance and authenticates itself in the
	// third handshake message.
	RoleInitiator HandshakeRole = iota
	// RoleResponder is the server side. It learns the initiator's
	// static key from the third handshake message.
	RoleResponder
)

// HandshakeConfig parameterises a single Noise XK handshake.
type HandshakeConfig struct {
	Role HandshakeRole

	// LocalStatic is this side's long-term keypair.
	LocalStatic Keypair

	// RemoteStatic is required for the initiator (it is the
	// pinned server identity); MUST be empty for the responder
	// (which learns it during the handshake).
	RemoteStatic []byte
}

// NewHandshake constructs a Noise XK HandshakeState configured per
// VWP/1. The caller drives it via WriteMessage / ReadMessage.
func NewHandshake(cfg HandshakeConfig) (*noise.HandshakeState, error) {
	if cfg.Role == RoleInitiator && len(cfg.RemoteStatic) == 0 {
		return nil, errors.New("initiator requires RemoteStatic")
	}
	if cfg.Role == RoleResponder && len(cfg.RemoteStatic) != 0 {
		return nil, errors.New("responder must not be given RemoteStatic")
	}

	state, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   CipherSuite,
		Pattern:       noise.HandshakeXK,
		Initiator:     cfg.Role == RoleInitiator,
		Prologue:      Prologue,
		StaticKeypair: noise.DHKey{Private: cfg.LocalStatic.Private, Public: cfg.LocalStatic.Public},
		PeerStatic:    cfg.RemoteStatic,
		Random:        rand.Reader,
	})
	if err != nil {
		return nil, fmt.Errorf("noise handshake init: %w", err)
	}
	return state, nil
}

// EncodePublicKey returns the base64 encoding of a public key suitable
// for inclusion in user-facing configuration.
func EncodePublicKey(pub []byte) string {
	return base64.StdEncoding.EncodeToString(pub)
}

// DecodePublicKey parses a base64-encoded public key.
func DecodePublicKey(s string) ([]byte, error) {
	pub, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	return pub, nil
}

// FillRandom fills b with cryptographically secure random bytes.
// Provided here to keep all entropy use in one auditable place.
func FillRandom(b []byte) error {
	_, err := io.ReadFull(rand.Reader, b)
	return err
}
