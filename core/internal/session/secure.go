// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"

	"github.com/redstone-md/veil/core/internal/bufpool"
	vcrypto "github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/transport"
)

// MaxCiphertextSize bounds the size of a single AEAD record on the
// wire. The 32 KiB ceiling comfortably accommodates a maximum-sized
// VWP/1 frame (header + max payload + max padding + AEAD tag).
const MaxCiphertextSize = 32 * 1024

// aeadTagSize is the Poly1305 tag appended to every sealed record.
const aeadTagSize = 16

// recordOverhead is the per-record wire overhead on top of the frame
// plaintext: the 4-octet length prefix plus the AEAD tag.
const recordOverhead = 4 + aeadTagSize

// maxPendingWrite bounds how many sealed-but-unwritten bytes the
// write-coalescing queue may hold while a flush is in progress.
// Senders beyond this block until the flusher drains, which pushes
// transport back-pressure (a full TCP send buffer) up to the stream
// writers exactly as a plain blocking Write would. 256 KiB keeps the
// userspace queue well under one BDP of a typical broadband link so
// interactive streams don't queue behind a bulk transfer for long.
const maxPendingWrite = 256 * 1024

// SecureChannel is a reliable, in-order, AEAD-protected message
// channel built on top of a transport.Conn and a pair of established
// Noise CipherStates.
//
// Each frame becomes one length-prefixed AEAD record on the wire.
//
// Write path (group commit): records are sealed in place, directly
// inside a pooled coalescing buffer, under a short critical section.
// Whichever sender finds no flush in progress becomes the flusher and
// writes the whole buffer with a single transport Write — and keeps
// writing whatever other senders appended meanwhile. Under load this
// turns N small frames from N goroutines into one syscall (and, on
// the Reality transport, one TLS flight), without adding a Nagle-style
// timer: an uncontended sender still goes straight to the wire.
//
// Read path: each record is read into a pooled buffer and decrypted in
// place; the dispatcher may hand the buffer straight to a stream's
// receive queue (zero-copy) or return it to the pool.
type SecureChannel struct {
	conn transport.Conn

	wmu      sync.Mutex
	wcond    sync.Cond
	send     aeadState
	wbuf     []byte // sealed records awaiting the flusher
	spare    []byte // recycled buffer swapped in while flushing
	flushing bool
	werr     error

	recvMu sync.Mutex
	recv   aeadState
	rhdr   [4]byte

	queuedAt atomic.Int64 // unix nanos of the last frame queued

	alg vcrypto.TransportCipher
	// rekey: both peers negotiated CONTROL/REKEY (capRekey), so the
	// sender rotates its key every rekeyInterval records.
	rekey bool
}

// controlRekey is the CONTROL op (docs/PROTOCOL.md §5.4) announcing
// that every later record from the sender uses the next key.
const controlRekey = 0x02

// rekeyInterval bounds the records sealed under one key. 2^23 records
// of ≤ 16 KiB is 128 GiB — far below the AES-GCM bound of ~2^32
// invocations and the ~2^36 blocks at which the distinguishing
// advantage against a 16 KiB-record GCM stream reaches 2^-32.
var rekeyInterval uint64 = 1 << 23

// rekeyInfo derives the next transport key: k' = HKDF-SHA256(k, info).
const rekeyInfo = "VWP/1 rekey"

// maxControlBacklog bounds queued-but-unwritten bytes when the
// dispatcher adds a control frame. sendControl skips the normal
// budget (so the reader never blocks on the writer), which a peer
// that sends PINGs but never reads could otherwise turn into
// unbounded memory.
const maxControlBacklog = maxPendingWrite + 64<<10

var errControlBacklog = errors.New("secure: peer is not reading (control backlog full)")

// Cipher reports the negotiated transport AEAD.
func (c *SecureChannel) Cipher() vcrypto.TransportCipher { return c.alg }

// aeadState is a Noise CipherState re-implemented without per-record
// allocations: flynn/noise builds a fresh 12-byte nonce slice on the
// heap for every Encrypt/Decrypt, which at 10 Gbit/s is ~90k garbage
// objects per second. Nonce layouts follow the Noise spec §12: 32 zero
// bits followed by the 64-bit counter, little-endian for ChaChaPoly
// and big-endian for AESGCM — so the ChaCha wire format is exactly
// what flynn/noise produced before.
type aeadState struct {
	aead      cipher.AEAD
	n         uint64
	bigEndian bool
	nonce     [chacha20poly1305.NonceSize]byte
	key       [32]byte // pre-derivation key, kept for rekeying
	alg       vcrypto.TransportCipher
}

// rotate switches to the next key in the chain and restarts the
// nonce counter (safe: the key is fresh).
func (s *aeadState) rotate() {
	var k [32]byte
	if _, err := io.ReadFull(hkdf.New(sha256.New, s.key[:], nil, []byte(rekeyInfo)), k[:]); err != nil {
		panic(err)
	}
	*s = newAEADState(k, 0, s.alg)
}

var errMaxNonce = errors.New("secure: nonce space exhausted")

// aesKeyInfo domain-separates the AES-256-GCM transport keys from the
// ChaChaPoly keys the handshake produced, so the same key never
// serves two algorithms.
const aesKeyInfo = "VWP/1 transport aes-256-gcm"

func newAEADState(key [32]byte, n uint64, alg vcrypto.TransportCipher) aeadState {
	if alg == vcrypto.CipherAES256GCM {
		var k [32]byte
		if _, err := io.ReadFull(hkdf.New(sha256.New, key[:], nil, []byte(aesKeyInfo)), k[:]); err != nil {
			panic(err) // HKDF over SHA-256 cannot fail for 32 bytes
		}
		blk, err := aes.NewCipher(k[:])
		if err != nil {
			panic(err)
		}
		g, err := cipher.NewGCM(blk)
		if err != nil {
			panic(err)
		}
		return aeadState{aead: g, n: n, bigEndian: true, key: key, alg: alg}
	}
	a, err := chacha20poly1305.New(key[:])
	if err != nil {
		// Only possible with a wrong key length, which [32]byte rules out.
		panic(err)
	}
	return aeadState{aead: a, n: n, key: key, alg: alg}
}

func (s *aeadState) next() ([]byte, error) {
	if s.n == math.MaxUint64 {
		return nil, errMaxNonce
	}
	if s.bigEndian {
		binary.BigEndian.PutUint64(s.nonce[4:], s.n)
	} else {
		binary.LittleEndian.PutUint64(s.nonce[4:], s.n)
	}
	s.n++
	return s.nonce[:], nil
}

// Encrypt seals plaintext and appends the result to out.
func (s *aeadState) Encrypt(out, ad, plaintext []byte) ([]byte, error) {
	nonce, err := s.next()
	if err != nil {
		return nil, err
	}
	return s.aead.Seal(out, nonce, plaintext, ad), nil
}

// Decrypt opens ciphertext and appends the plaintext to out.
func (s *aeadState) Decrypt(out, ad, ciphertext []byte) ([]byte, error) {
	nonce, err := s.next()
	if err != nil {
		return nil, err
	}
	return s.aead.Open(out, nonce, ciphertext, ad)
}

// NewSecureChannel pairs a transport with the CipherStates produced
// by a completed Noise handshake.
func NewSecureChannel(conn transport.Conn, est *Established) *SecureChannel {
	c := &SecureChannel{
		conn:  conn,
		send:  newAEADState(est.Send.UnsafeKey(), est.Send.Nonce(), est.Cipher),
		recv:  newAEADState(est.Recv.UnsafeKey(), est.Recv.Nonce(), est.Cipher),
		alg:   est.Cipher,
		rekey: est.Rekey,
	}
	c.wcond.L = &c.wmu
	return c
}

// SendFrame encrypts plaintext as a single AEAD record and writes it
// to the underlying transport with a 4-octet big-endian length
// prefix. Safe for concurrent use.
//
// A nil return means the record was accepted into the ordered output
// queue; a transport failure that happens after the hand-off is
// reported by the next send (and by the read side, which observes the
// dead connection).
func (c *SecureChannel) SendFrame(plaintext []byte) error {
	if len(plaintext)+aeadTagSize > MaxCiphertextSize {
		return fmt.Errorf("secure: plaintext too large: %d", len(plaintext))
	}
	if err := c.lockAppend(len(plaintext) + recordOverhead); err != nil {
		return err
	}
	slot := c.reserveLocked(len(plaintext))
	copy(slot, plaintext)
	if err := c.sealLocked(slot); err != nil {
		c.wmu.Unlock()
		return err
	}
	return c.unlockAndFlush()
}

// sendFrame is the zero-copy variant used by the session: the frame
// header and payload are written straight into the coalescing buffer
// and sealed in place.
func (c *SecureChannel) sendFrame(t frame.Type, flags uint8, streamID uint32, payload []byte, padding int) error {
	if err := c.lockAppend(frame.HeaderSize + len(payload) + padding + recordOverhead); err != nil {
		return err
	}
	if err := c.appendFrameLocked(t, flags, streamID, payload, padding); err != nil {
		c.wmu.Unlock()
		return err
	}
	return c.unlockAndFlush()
}

// sendControl queues a small control frame (PING/PONG, the dispatcher's
// STREAM_CLOSE) without ever blocking the caller on the network: it
// bypasses the pending-write budget and, if no flush is running,
// starts one on a fresh goroutine instead of flushing itself. The
// session dispatcher must use this — if it became the flusher it
// would stop reading the socket while writing, and two peers doing
// that with full TCP buffers would deadlock each other.
func (c *SecureChannel) sendControl(t frame.Type, streamID uint32, payload []byte) error {
	c.wmu.Lock()
	if c.werr != nil {
		err := c.werr
		c.wmu.Unlock()
		return err
	}
	if len(c.wbuf) > maxControlBacklog {
		c.wmu.Unlock()
		return errControlBacklog
	}
	if err := c.appendFrameLocked(t, 0, streamID, payload, 0); err != nil {
		c.wmu.Unlock()
		return err
	}
	if c.flushing {
		c.wmu.Unlock()
		return nil
	}
	c.flushing = true
	c.wmu.Unlock()
	go func() {
		c.wmu.Lock()
		c.flushing = false // unlockAndFlush re-claims it
		_ = c.unlockAndFlush()
	}()
	return nil
}

// sendData splits p into STREAM_DATA frames of at most chunk bytes
// and queues all of them under ONE critical section, so a 64 KiB
// application write costs one lock round trip and (uncontended) one
// transport Write instead of five.
func (c *SecureChannel) sendData(streamID uint32, p []byte, chunk int) error {
	frames := (len(p) + chunk - 1) / chunk
	if err := c.lockAppend(len(p) + frames*(frame.HeaderSize+recordOverhead)); err != nil {
		return err
	}
	for len(p) > 0 {
		n := min(len(p), chunk)
		if err := c.appendFrameLocked(frame.TypeStreamData, 0, streamID, p[:n], 0); err != nil {
			c.wmu.Unlock()
			return err
		}
		p = p[n:]
	}
	return c.unlockAndFlush()
}

// lockAppend acquires wmu, waiting while the pending queue is over
// budget. On success it returns with wmu held.
func (c *SecureChannel) lockAppend(need int) error {
	c.wmu.Lock()
	for c.werr == nil && c.flushing && len(c.wbuf) > 0 && len(c.wbuf)+need > maxPendingWrite {
		c.wcond.Wait()
	}
	if c.werr != nil {
		err := c.werr
		c.wmu.Unlock()
		return err
	}
	return nil
}

// reserveLocked extends wbuf by one record of plainLen plaintext
// bytes and returns the plaintext slot. The 4-octet length prefix
// sits immediately before the slot and the tag room immediately after.
func (c *SecureChannel) reserveLocked(plainLen int) []byte {
	need := plainLen + recordOverhead
	off := len(c.wbuf)
	if cap(c.wbuf)-off < need {
		nb := bufpool.Get(max(off+need, 2*cap(c.wbuf), 16*1024))[:off]
		copy(nb, c.wbuf)
		bufpool.Put(c.wbuf)
		c.wbuf = nb
	}
	c.wbuf = c.wbuf[:off+need]
	return c.wbuf[off+4 : off+4+plainLen]
}

// sealLocked encrypts the most recently reserved slot in place and
// fills in its length prefix.
func (c *SecureChannel) sealLocked(slot []byte) error {
	// Seal with dst = slot[:0] reuses the plaintext storage exactly,
	// which the AEAD contract allows; the tag lands in the room
	// reserveLocked left behind the slot.
	sealed, err := c.send.Encrypt(slot[:0], nil, slot)
	if err != nil {
		c.wbuf = c.wbuf[:len(c.wbuf)-len(slot)-recordOverhead]
		return fmt.Errorf("secure: encrypt: %w", err)
	}
	start := len(c.wbuf) - len(sealed) - 4
	binary.BigEndian.PutUint32(c.wbuf[start:start+4], uint32(len(sealed)))
	if c.rekey && c.send.n >= rekeyInterval {
		return c.rekeySendLocked()
	}
	return nil
}

// rekeySendLocked seals a CONTROL/REKEY record under the current key
// and switches the send state to the next key.
func (c *SecureChannel) rekeySendLocked() error {
	plain := frame.HeaderSize + 1
	slot := c.reserveLocked(plain)
	frame.PutHeader(slot, frame.TypeControl, 0, 0, 1, 0)
	slot[frame.HeaderSize] = controlRekey
	sealed, err := c.send.Encrypt(slot[:0], nil, slot)
	if err != nil {
		c.wbuf = c.wbuf[:len(c.wbuf)-plain-recordOverhead]
		return fmt.Errorf("secure: encrypt: %w", err)
	}
	start := len(c.wbuf) - len(sealed) - 4
	binary.BigEndian.PutUint32(c.wbuf[start:start+4], uint32(len(sealed)))
	c.send.rotate()
	return nil
}

// rekeyRecv follows a peer's CONTROL/REKEY. Called by the dispatcher,
// which reads records sequentially, so the next record is decrypted
// with the new key.
func (c *SecureChannel) rekeyRecv() error {
	if !c.rekey {
		return errors.New("secure: unexpected REKEY (not negotiated)")
	}
	c.recvMu.Lock()
	c.recv.rotate()
	c.recvMu.Unlock()
	return nil
}

func (c *SecureChannel) appendFrameLocked(t frame.Type, flags uint8, streamID uint32, payload []byte, padding int) error {
	if len(payload) > frame.MaxPayload {
		return fmt.Errorf("secure: frame payload too large: %d", len(payload))
	}
	if padding < 0 || padding > frame.MaxPadding {
		return fmt.Errorf("secure: frame padding out of range: %d", padding)
	}
	plain := frame.HeaderSize + len(payload) + padding
	if plain+aeadTagSize > MaxCiphertextSize {
		return fmt.Errorf("secure: plaintext too large: %d", plain)
	}
	slot := c.reserveLocked(plain)
	c.queuedAt.Store(nanotime())
	frame.PutHeader(slot, t, flags, streamID, len(payload), padding)
	copy(slot[frame.HeaderSize:], payload)
	clear(slot[frame.HeaderSize+len(payload):])
	return c.sealLocked(slot)
}

// unlockAndFlush is called with wmu held. If another goroutine is
// already flushing, the freshly queued records ride along with it and
// we return immediately. Otherwise we become the flusher and write
// until the queue is empty. Always returns with wmu released.
func (c *SecureChannel) unlockAndFlush() error {
	if c.flushing {
		c.wmu.Unlock()
		return nil
	}
	c.flushing = true
	for len(c.wbuf) > 0 && c.werr == nil {
		buf := c.wbuf
		c.wbuf = c.spare[:0]
		c.spare = nil
		c.wmu.Unlock()
		_, err := c.conn.Write(buf)
		c.wmu.Lock()
		if c.spare == nil {
			c.spare = buf[:0]
		} else {
			bufpool.Put(buf)
		}
		if err != nil && c.werr == nil {
			c.werr = fmt.Errorf("secure: write: %w", err)
		}
		c.wcond.Broadcast()
	}
	c.flushing = false
	// Idle: hand both buffers back to the pool so a quiet session
	// holds no write memory at all.
	bufpool.Put(c.spare)
	c.spare = nil
	bufpool.Put(c.wbuf)
	c.wbuf = nil
	err := c.werr
	c.wcond.Broadcast()
	c.wmu.Unlock()
	return err
}

// recvRecord reads and decrypts one record. It returns the pooled
// buffer backing the plaintext; ownership passes to the caller, who
// must eventually bufpool.Put it (or hand it on to someone who will).
//
// Not safe for concurrent use with itself (guarded by recvMu anyway).
func (c *SecureChannel) recvRecord() (buf, plain []byte, err error) {
	c.recvMu.Lock()
	defer c.recvMu.Unlock()

	if _, err := io.ReadFull(c.conn, c.rhdr[:]); err != nil {
		return nil, nil, err
	}
	n := binary.BigEndian.Uint32(c.rhdr[:])
	if n == 0 {
		return nil, nil, errors.New("secure: zero-length record")
	}
	if n > MaxCiphertextSize {
		return nil, nil, fmt.Errorf("secure: ciphertext too large: %d", n)
	}
	buf = bufpool.Get(int(n))
	if _, err := io.ReadFull(c.conn, buf); err != nil {
		bufpool.Put(buf)
		return nil, nil, fmt.Errorf("secure: read body: %w", err)
	}
	plain, err = c.recv.Decrypt(buf[:0], nil, buf)
	if err != nil {
		bufpool.Put(buf)
		return nil, nil, fmt.Errorf("secure: decrypt: %w", err)
	}
	return buf, plain, nil
}

// RecvFrame reads one AEAD record from the underlying transport and
// returns the decrypted plaintext in a freshly allocated slice. It
// returns io.EOF when the peer has cleanly closed its side.
//
// The session dispatcher uses the zero-copy recvRecord instead; this
// wrapper exists for callers that want an owned slice.
func (c *SecureChannel) RecvFrame() ([]byte, error) {
	buf, plain, err := c.recvRecord()
	if err != nil {
		return nil, err
	}
	out := append([]byte(nil), plain...)
	bufpool.Put(buf)
	return out, nil
}

// lastQueued reports when the last frame was queued, as a duration
// since start (0 if never or before start).
func (c *SecureChannel) lastQueued(start time.Time) time.Duration {
	q := c.queuedAt.Load()
	if q == 0 {
		return 0
	}
	return time.Unix(0, q).Sub(start)
}

func nanotime() int64 { return time.Now().UnixNano() }

// Close closes the underlying transport.
func (c *SecureChannel) Close() error { return c.conn.Close() }
