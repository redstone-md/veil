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
	mrand "math/rand/v2"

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
	// DenyPolicy is, for an initiator, the targets the responder
	// advertised it refuses to dial. Empty for a responder.
	DenyPolicy DenyPolicy
	// Device is, for a responder, the device the initiator announced in
	// msg3; nil when it sent none or a malformed section. Nil for an
	// initiator.
	Device *Device
}

// HandshakeAsInitiator performs the Noise XK initiator role over
// conn and returns the established CipherStates. device, when not nil, is
// announced to the responder in msg3.
func HandshakeAsInitiator(conn transport.Conn, local crypto.Keypair, remoteStatic []byte, device *Device) (*Established, error) {
	hs, err := crypto.NewHandshake(crypto.HandshakeConfig{
		Role:         crypto.RoleInitiator,
		LocalStatic:  local,
		RemoteStatic: remoteStatic,
	})
	if err != nil {
		return nil, err
	}
	return runInitiator(conn, hs, remoteStatic, device)
}

// HandshakeAsResponder performs the Noise XK responder role over
// conn and returns the established CipherStates plus the learned
// peer static key. deny is the policy advertised to the initiator in
// msg2 (the zero value advertises none); it must pass DenyPolicy.Check.
func HandshakeAsResponder(conn transport.Conn, local crypto.Keypair, deny DenyPolicy) (*Established, error) {
	if err := deny.Check(); err != nil {
		return nil, err
	}
	hs, err := crypto.NewHandshake(crypto.HandshakeConfig{
		Role:        crypto.RoleResponder,
		LocalStatic: local,
	})
	if err != nil {
		return nil, err
	}
	return runResponder(conn, hs, deny)
}

func runInitiator(conn transport.Conn, hs *noise.HandshakeState, remoteStatic []byte, device *Device) (*Established, error) {
	// XK pattern: -> e
	// msg1 payload: random padding only (encrypted under es; every
	// responder, including pre-padding releases, ignores it).
	msg, _, _, err := hs.WriteMessage(nil, handshakePadding(padMsg1Min, padMsg1Max))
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
	flags := parseCaps(offer)
	var deny DenyPolicy
	if flags&capDenyPolicy != 0 {
		deny = parseDenyPolicy(offer[2:])
	}
	cipher := crypto.CipherChaChaPoly
	var selected uint8
	if flags&capAESGCM != 0 && crypto.HasAESGCMHardware() {
		cipher = crypto.CipherAES256GCM
		selected |= capAESGCM
	}
	selection := encodeSelection(selected, device)
	selection = withPadding(selection, padMsg3Min, padMsg3Max)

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
		DenyPolicy: deny,
	}, nil
}

func runResponder(conn transport.Conn, hs *noise.HandshakeState, deny DenyPolicy) (*Established, error) {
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
	msg, _, _, err := hs.WriteMessage(nil, withPadding(encodeOffer(offer, deny), padMsg2Min, padMsg2Max))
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
	sel := parseCaps(selection)
	var device *Device
	if sel&capDevice != 0 {
		device = parseDevice(selection[2:])
	}
	if sel&capAESGCM != 0 {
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
		Device:     device,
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
	// capDenyPolicy, msg2 only: a deny-policy section (see
	// appendDenyPolicy) follows the flags, before the padding.
	capDenyPolicy uint8 = 1 << 1
	// capDevice, msg3 only: a device section (see appendDevice) follows
	// the flags, before the padding.
	capDevice uint8 = 1 << 2
)

// Handshake padding (docs/PROTOCOL.md §3.7). Without it the three
// Noise messages have fixed lengths (34 / 50 / 66 octets on the wire)
// and are the first application records after the outer TLS
// handshake — a trivially matchable signature for a DPI box that
// already looks for "TLS-in-TLS" record patterns. The ranges below
// put them in the size band of a browser's first HTTP/2 flights
// (connection preface + SETTINGS + HEADERS, then the server's
// SETTINGS / response HEADERS).
const (
	padMsg1Min, padMsg1Max = 180, 560
	padMsg2Min, padMsg2Max = 60, 1100
	padMsg3Min, padMsg3Max = 40, 380
)

func handshakePadding(lo, hi int) []byte {
	n := lo + mrand.IntN(hi-lo+1)
	return make([]byte, n) // zeros: the payload is encrypted
}

// withPadding appends random-length padding after a caps payload. A
// padded payload always carries the caps header (even with no flags)
// so a receiver can never mistake padding bytes for capabilities.
func withPadding(caps []byte, lo, hi int) []byte {
	if len(caps) == 0 {
		caps = []byte{capsVersion, 0}
	}
	return append(caps, handshakePadding(lo, hi)...)
}

func encodeCaps(flags uint8) []byte {
	if flags == 0 {
		return nil
	}
	return []byte{capsVersion, flags}
}

// encodeOffer is the msg2 caps payload: the flags, then the deny
// policy section when there is a policy.
func encodeOffer(flags uint8, deny DenyPolicy) []byte {
	if deny.Empty() {
		return encodeCaps(flags)
	}
	return appendDenyPolicy([]byte{capsVersion, flags | capDenyPolicy}, deny)
}

// encodeSelection is the msg3 caps payload: the flags, then the device
// section when there is a device.
func encodeSelection(flags uint8, device *Device) []byte {
	if device == nil {
		return encodeCaps(flags)
	}
	return appendDevice([]byte{capsVersion, flags | capDevice}, *device)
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
