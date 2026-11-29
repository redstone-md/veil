// Package session orchestrates a Noise XK handshake over a transport
// connection, returning the established AEAD CipherStates that the
// caller uses to send and receive VWP/1 frames.
//
// At v0 the handshake is performed with length-prefixed messages on
// a single bidirectional stream. The framing is internal to the
// handshake itself and is replaced by the VWP/1 frame format once
// the session is established.
package session

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/flynn/noise"

	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/transport"
)

// Established is the result of a completed Noise XK handshake.
type Established struct {
	// Send is the CipherState used to encrypt outgoing application
	// frames.
	Send *noise.CipherState
	// Recv is the CipherState used to decrypt incoming application
	// frames.
	Recv *noise.CipherState
	// Cipher is the negotiated transport AEAD (see capability
	// negotiation below). Zero value = ChaCha20-Poly1305.
	Cipher crypto.TransportCipher
	// PeerStatic is the long-term public key of the authenticated
	// peer. For an initiator this equals the pinned RemoteStatic
	// it provided. For a responder this is the freshly-learned
	// initiator key.
	PeerStatic []byte
}

// HandshakeAsInitiator performs the Noise XK initiator role over
// conn and returns the established CipherStates.
func HandshakeAsInitiator(conn transport.Conn, local crypto.Keypair, remoteStatic []byte) (*Established, error) {
	hs, err := crypto.NewHandshake(crypto.HandshakeConfig{
		Role:         crypto.RoleInitiator,
		LocalStatic:  local,
		RemoteStatic: remoteStatic,
	})
	if err != nil {
		return nil, err
	}
	return runInitiator(conn, hs, remoteStatic)
}

// HandshakeAsResponder performs the Noise XK responder role over
// conn and returns the established CipherStates plus the learned
// peer static key.
func HandshakeAsResponder(conn transport.Conn, local crypto.Keypair) (*Established, error) {
	hs, err := crypto.NewHandshake(crypto.HandshakeConfig{
		Role:        crypto.RoleResponder,
		LocalStatic: local,
	})
	if err != nil {
		return nil, err
	}
	return runResponder(conn, hs)
}

func runInitiator(conn transport.Conn, hs *noise.HandshakeState, remoteStatic []byte) (*Established, error) {
	// XK pattern: -> e
	msg, _, _, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("xk msg1 write: %w", err)
	}
	if err := writeFramed(conn, msg); err != nil {
		return nil, err
	}

	// <- e, ee, s, es
	in, err := readFramed(conn)
	if err != nil {
		return nil, err
	}
	offer, _, _, err := hs.ReadMessage(nil, in)
	if err != nil {
		return nil, fmt.Errorf("xk msg2 read: %w", err)
	}

	// Pick the transport cipher from the responder's (authenticated,
	// encrypted) offer. A responder that predates negotiation sends
	// an empty payload, which parses as "no capabilities".
	cipher := crypto.CipherChaChaPoly
	var selection []byte
	if parseCaps(offer)&capAESGCM != 0 && crypto.HasAESGCMHardware() {
		cipher = crypto.CipherAES256GCM
		selection = encodeCaps(capAESGCM)
	}

	// -> s, se
	msg, sendCS, recvCS, err := hs.WriteMessage(nil, selection)
	if err != nil {
		return nil, fmt.Errorf("xk msg3 write: %w", err)
	}
	if err := writeFramed(conn, msg); err != nil {
		return nil, err
	}
	if sendCS == nil || recvCS == nil {
		return nil, errors.New("handshake produced no cipher states")
	}
	return &Established{
		Send:       sendCS,
		Recv:       recvCS,
		Cipher:     cipher,
		PeerStatic: remoteStatic,
	}, nil
}

func runResponder(conn transport.Conn, hs *noise.HandshakeState) (*Established, error) {
	// -> e
	in, err := readFramed(conn)
	if err != nil {
		return nil, err
	}
	if _, _, _, err := hs.ReadMessage(nil, in); err != nil {
		return nil, fmt.Errorf("xk msg1 read: %w", err)
	}

	// <- e, ee, s, es — carrying our capability offer. The payload is
	// encrypted under es and authenticated by the transcript hash, so
	// an on-path attacker can neither read nor strip it.
	var offer uint8
	if crypto.HasAESGCMHardware() {
		offer |= capAESGCM
	}
	msg, _, _, err := hs.WriteMessage(nil, encodeCaps(offer))
	if err != nil {
		return nil, fmt.Errorf("xk msg2 write: %w", err)
	}
	if err := writeFramed(conn, msg); err != nil {
		return nil, err
	}

	// -> s, se
	in, err = readFramed(conn)
	if err != nil {
		return nil, err
	}
	selection, recvCS, sendCS, err := hs.ReadMessage(nil, in)
	if err != nil {
		return nil, fmt.Errorf("xk msg3 read: %w", err)
	}
	if sendCS == nil || recvCS == nil {
		return nil, errors.New("handshake produced no cipher states")
	}
	cipher := crypto.CipherChaChaPoly
	if sel := parseCaps(selection); sel&capAESGCM != 0 {
		if offer&capAESGCM == 0 {
			return nil, errors.New("xk msg3: initiator selected a cipher we did not offer")
		}
		cipher = crypto.CipherAES256GCM
	}
	return &Established{
		Send:       sendCS,
		Recv:       recvCS,
		Cipher:     cipher,
		PeerStatic: hs.PeerStatic(),
	}, nil
}

// maxHandshakeMessage caps the size of any single Noise XK handshake
// frame to a generous value that comfortably exceeds the largest
// expected (~96-byte) handshake message but rejects garbage early.
const maxHandshakeMessage = 4096

// Capability negotiation (docs/PROTOCOL.md §3.4). Handshake payloads
// are versioned bitmasks: [capsVersion, flags...]. Unknown versions,
// unknown bits and trailing bytes are ignored, so future capabilities
// can be added without breaking older peers — which in turn ignore
// the payload entirely.
const (
	capsVersion = 0x01
	// capAESGCM: in msg2 (responder → initiator) "I have hardware
	// AES-GCM"; in msg3 (initiator → responder) "switch the transport
	// phase to AES-256-GCM".
	capAESGCM uint8 = 1 << 0
)

func encodeCaps(flags uint8) []byte {
	if flags == 0 {
		return nil
	}
	return []byte{capsVersion, flags}
}

func parseCaps(b []byte) uint8 {
	if len(b) < 2 || b[0] != capsVersion {
		return 0
	}
	return b[1]
}

func writeFramed(w io.Writer, b []byte) error {
	if len(b) > maxHandshakeMessage {
		return fmt.Errorf("handshake message too large: %d", len(b))
	}
	// Header and body in one Write: one TLS record / one QUIC frame
	// instead of a distinctive 2-byte record followed by the body.
	out := make([]byte, 2+len(b))
	binary.BigEndian.PutUint16(out[:2], uint16(len(b)))
	copy(out[2:], b)
	if _, err := w.Write(out); err != nil {
		return fmt.Errorf("write handshake: %w", err)
	}
	return nil
}

func readFramed(r io.Reader) ([]byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, fmt.Errorf("read handshake header: %w", err)
	}
	n := binary.BigEndian.Uint16(hdr[:])
	if n > maxHandshakeMessage {
		return nil, fmt.Errorf("handshake message too large: %d", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, fmt.Errorf("read handshake body: %w", err)
	}
	return buf, nil
}
