// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package realitytr

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"
)

// SessionIDSize is the fixed length of the TLS SessionID we use to
// transport the Reality auth tag. 32 octets is the upper bound the
// TLS spec allows for SessionID and matches what Chrome sends, so
// using the full size does not introduce a length anomaly.
const SessionIDSize = 32

// AuthSecretSize is the length of the derived pre-shared secret
// used to compute auth tags.
const AuthSecretSize = 32

// timeBucketSeconds quantises the timestamp embedded in the auth
// tag so a small clock skew between client and server does not
// reject a legitimate connection. 60 s is wide enough for typical
// NTP-synchronised hosts; the replay window then gives further
// tolerance.
const timeBucketSeconds = 60

// AcceptedClockSkewBuckets controls how many time-buckets on either
// side of the server's "now" the verifier will accept. With the
// default 60-second bucket, the value 5 yields a ±5 minute window.
const AcceptedClockSkewBuckets = 5

// Errors returned by the auth verifier.
var (
	ErrAuthMissing     = errors.New("realitytr: session id absent")
	ErrAuthBadSize     = errors.New("realitytr: session id wrong size")
	ErrAuthBadTag      = errors.New("realitytr: auth tag mismatch")
	ErrAuthExpired     = errors.New("realitytr: auth tag outside acceptable time window")
	ErrAuthReplayed    = errors.New("realitytr: auth tag previously seen (replay)")
	ErrAuthShortSecret = errors.New("realitytr: auth secret too short")
)

// DeriveAuthSecret produces the per-deployment pre-shared secret
// that both sides feed into the auth tag computation.
//
// The derivation mixes a fixed domain-separator string with the
// server's long-term Noise XK static public key. Both sides hold
// that public key in configuration, so neither side needs an extra
// secret. An attacker who does NOT possess the server's static key
// cannot recompute the secret and therefore cannot forge a valid
// auth tag.
//
// Anyone reading the public key off a leaked client config can of
// course forge tags; the same person already holds the credential
// to authenticate as a Veil client, so the threat is moot.
func DeriveAuthSecret(serverStaticPub []byte) ([]byte, error) {
	if len(serverStaticPub) < 16 {
		return nil, ErrAuthShortSecret
	}
	h := sha256.New()
	h.Write([]byte("VEIL-REALITY-V1\x00"))
	h.Write(serverStaticPub)
	return h.Sum(nil)[:AuthSecretSize], nil
}

// Auth tag versions.
//
// v1 (releases before 2026-11):
//
//	tag = HMAC-SHA256(secret, nonce || bucket_be8)[:16]
//
// It authenticates only the SessionID itself, so an on-path observer
// that captures a genuine ClientHello can drop it and send its own
// ClientHello carrying the same SessionID: the server accepts it and
// answers with a forged certificate instead of the target's — which
// confirms the server is not the site it claims to be.
//
// v2 binds the tag to the whole ClientHello (its random, key_share,
// SNI, ...):
//
//	h   = SHA-256(ClientHello handshake message, SessionID bytes zeroed)
//	tag = HMAC-SHA256(secret, "VEIL-R2" || nonce || bucket_be8 || h)[:16]
//
// so a copied SessionID is useless in any other ClientHello.
const tagV2Label = "VEIL-R2"

// BuildAuthSessionID returns a v1 SessionID (nonce || tag).
//
// Deprecated: v1 tags are not bound to the ClientHello; use
// BuildBoundSessionID. Kept for tests and compatibility tooling.
func BuildAuthSessionID(secret []byte) ([]byte, error) {
	if len(secret) < 16 {
		return nil, ErrAuthShortSecret
	}
	out := make([]byte, SessionIDSize)
	if _, err := rand.Read(out[:16]); err != nil {
		return nil, fmt.Errorf("realitytr: read entropy: %w", err)
	}
	copy(out[16:], computeTag(secret, out[:16], currentBucket()))
	return out, nil
}

// BuildBoundSessionID returns a v2 SessionID for a ClientHello whose
// handshake-message hash (SessionID zeroed) is helloHash.
func BuildBoundSessionID(secret []byte, helloHash [32]byte) ([]byte, error) {
	if len(secret) < 16 {
		return nil, ErrAuthShortSecret
	}
	out := make([]byte, SessionIDSize)
	if _, err := rand.Read(out[:16]); err != nil {
		return nil, fmt.Errorf("realitytr: read entropy: %w", err)
	}
	copy(out[16:], computeTagV2(secret, out[:16], currentBucket(), helloHash))
	return out, nil
}

// HashHello returns the v2 binding hash of a ClientHello handshake
// message (starting with the HandshakeType octet): SHA-256 over the
// message with the 32 SessionID octets zeroed. ok is false when the
// message does not carry a 32-octet SessionID.
func HashHello(msg []byte) (h [32]byte, ok bool) {
	const sidOff = 4 + 2 + 32 // handshake header, version, random
	if len(msg) < sidOff+1+SessionIDSize || msg[sidOff] != SessionIDSize {
		return h, false
	}
	d := sha256.New()
	d.Write(msg[:sidOff+1])
	var zero [SessionIDSize]byte
	d.Write(zero[:])
	d.Write(msg[sidOff+1+SessionIDSize:])
	copy(h[:], d.Sum(nil))
	return h, true
}

// Verifier checks SessionIDs received from clients and tracks
// already-seen nonces to reject replays.
type Verifier struct {
	secret []byte
	// AllowV1 accepts unbound v1 tags (older clients). See tagV2Label.
	AllowV1 bool

	mu       sync.Mutex
	seen     map[[16]byte]int64 // nonce → bucket of first observation
	maxSeen  int                // hard cap on map size
	lastSwap int64
}

// NewVerifier constructs a Verifier bound to secret. v1 tags are
// accepted (AllowV1) until clients have upgraded.
func NewVerifier(secret []byte) *Verifier {
	return &Verifier{
		secret:  append([]byte(nil), secret...),
		AllowV1: true,
		seen:    make(map[[16]byte]int64),
		maxSeen: 1 << 17,
	}
}

// ErrAuthCacheFull is returned when the replay cache is full: the
// verifier refuses new tags rather than forgetting live ones (which
// would let a replay through). Filling it requires valid tags, i.e.
// the secret.
var ErrAuthCacheFull = errors.New("realitytr: replay cache full")

// ErrAuthUnbound reports a valid v1 tag when v1 is not allowed.
var ErrAuthUnbound = errors.New("realitytr: v1 (unbound) auth tag refused")

// Verify checks a v1 SessionID. Equivalent to VerifyHello without a
// ClientHello hash.
func (v *Verifier) Verify(id []byte) error {
	_, err := v.VerifyHello(id, nil)
	return err
}

// VerifyHello returns nil if id is a valid auth tag for the
// configured secret — bound to helloHash (v2), or, if AllowV1 and
// no v2 tag matches, an unbound v1 tag — issued within the clock-skew
// window and not seen before. v1 reports whether the tag was v1.
func (v *Verifier) VerifyHello(id []byte, helloHash *[32]byte) (v1 bool, err error) {
	if len(id) == 0 {
		return false, ErrAuthMissing
	}
	if len(id) != SessionIDSize {
		return false, ErrAuthBadSize
	}
	nonce, tag := id[:16], id[16:]

	now := currentBucket()
	var matched int64
	found := false
	if helloHash != nil {
		for delta := -AcceptedClockSkewBuckets; delta <= AcceptedClockSkewBuckets && !found; delta++ {
			b := now + int64(delta)
			if hmac.Equal(computeTagV2(v.secret, nonce, b, *helloHash), tag) {
				matched, found = b, true
			}
		}
	}
	for delta := -AcceptedClockSkewBuckets; delta <= AcceptedClockSkewBuckets && !found; delta++ {
		b := now + int64(delta)
		if hmac.Equal(computeTag(v.secret, nonce, b), tag) {
			matched, found, v1 = b, true, true
		}
	}
	if !found {
		return false, ErrAuthBadTag
	}
	if v1 && !v.AllowV1 {
		return true, ErrAuthUnbound
	}

	var nonceArr [16]byte
	copy(nonceArr[:], nonce)
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.seen[nonceArr]; ok {
		return v1, ErrAuthReplayed
	}
	v.maybeRotate(now)
	if len(v.seen) >= v.maxSeen {
		return v1, ErrAuthCacheFull
	}
	v.seen[nonceArr] = matched
	return v1, nil
}

// maybeRotate forgets nonces that can no longer verify (outside the
// clock-skew window). Runs at most once per bucket.
func (v *Verifier) maybeRotate(nowBucket int64) {
	if nowBucket == v.lastSwap {
		return
	}
	v.lastSwap = nowBucket
	cutoff := nowBucket - int64(AcceptedClockSkewBuckets) - 1
	for k, seenBucket := range v.seen {
		if seenBucket < cutoff {
			delete(v.seen, k)
		}
	}
}

func computeTag(secret, nonce []byte, bucket int64) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write(nonce)
	var bb [8]byte
	binary.BigEndian.PutUint64(bb[:], uint64(bucket))
	mac.Write(bb[:])
	return mac.Sum(nil)[:16]
}

func computeTagV2(secret, nonce []byte, bucket int64, helloHash [32]byte) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(tagV2Label))
	mac.Write(nonce)
	var bb [8]byte
	binary.BigEndian.PutUint64(bb[:], uint64(bucket))
	mac.Write(bb[:])
	mac.Write(helloHash[:])
	return mac.Sum(nil)[:16]
}

func currentBucket() int64 {
	return time.Now().Unix() / int64(timeBucketSeconds)
}
