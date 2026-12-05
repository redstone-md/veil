// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redstone-md/veil/core/internal/bufpool"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/frame"
)

// Role identifies which side of a session this peer is.
type Role int

// Role values are aliases of the corresponding handshake roles so
// callers can use the same constants throughout the stack.
const (
	RoleClient Role = Role(crypto.RoleInitiator)
	RoleServer Role = Role(crypto.RoleResponder)
)

// DefaultStreamRecvBuffer is the INITIAL per-stream receive window
// we advertise. Receive memory is allocated lazily (see rxQueue), so
// this is a credit limit, not a per-stream allocation: an idle stream
// costs nothing regardless of its window.
//
// Streams that prove the window is their bottleneck auto-tune it
// upward (see Stream.consumedLocked) toward MaxStreamRecvBuffer. At
// 50 ms RTT the 256 KiB floor alone gives ~40 Mbit/s per flow; the
// 16 MiB ceiling ~2.6 Gbit/s at 50 ms and ~670 Mbit/s at 200 ms.
const DefaultStreamRecvBuffer = 1 << 18 // 256 KiB

// MaxStreamRecvBuffer is the default auto-tuning ceiling for a single
// stream's receive window (Options.MaxStreamWindow overrides it). The
// window only grows while the consumer keeps up at line rate, so the
// ceiling bounds memory for fast flows; slow consumers stay at the
// floor.
const MaxStreamRecvBuffer = 16 << 20 // 16 MiB

// DefaultKeepAlive is the PING interval used to measure RTT and to
// detect a dead peer. A session that hears nothing at all from its
// peer for keepAliveMisses intervals is torn down.
const DefaultKeepAlive = 20 * time.Second

// keepAliveMisses is how many silent keep-alive intervals end the
// session.
const keepAliveMisses = 3

// streamDataChunk caps how many plaintext bytes one STREAM_DATA frame
// carries on the wire. Sized just under frame.MaxPayload (16383)
// minus header (12) and a 64-byte padding budget so an active
// shaper can still grow each frame to PadTarget without splitting,
// and so the sealed record (+20 B) fits one 16 KiB TLS record and the
// 16 KiB buffer-pool class.
const streamDataChunk = 14 * 1024

// Session is a multiplexed, encrypted, full-duplex pipe established
// between a Veil client and a Veil server.
//
// One Session owns one SecureChannel. Multiple Streams flow over the
// session concurrently; their open/close/data lifecycle is signalled
// with VWP/1 frames.
type Session struct {
	secure *SecureChannel
	role   Role
	logger *slog.Logger
	shaper Shaper

	streamsMu sync.Mutex
	streams   map[uint32]*Stream

	nextOutbound atomic.Uint32
	incoming     chan *Stream

	maxWindow  uint32
	recvBudget int64        // Options.RecvBudget; 0 = none
	rxWindows  atomic.Int64 // receive windows of the live streams, summed
	keepAlive  time.Duration
	noEarlyPad bool
	stallFloor time.Duration
	start      time.Time    // monotonic epoch for PING timestamps
	srtt       atomic.Int64 // smoothed RTT in ns (0 = no sample yet)
	lastRecv   atomic.Int64 // ns since start of the last received record
	bytesIn    atomic.Int64 // record bytes received
	rxHeld     atomic.Int64 // received stream bytes not yet read, all streams

	closeOnce sync.Once
	closeErr  error
	closed    chan struct{}
}

// Options configures a new Session.
type Options struct {
	// Role is RoleClient or RoleServer.
	Role Role
	// Logger receives session-level diagnostic events. If nil,
	// slog.Default() is used.
	Logger *slog.Logger
	// Shaper, when non-nil, is consulted by every outgoing
	// STREAM_DATA frame to apply the mimicry layer (padding + write
	// delay). nil disables shaping.
	Shaper Shaper
	// MaxStreamWindow caps per-stream receive-window auto-tuning.
	// 0 selects MaxStreamRecvBuffer. Values below
	// DefaultStreamRecvBuffer disable growth.
	MaxStreamWindow uint32
	// RecvBudget caps all streams' receive windows together, bounding
	// the data the peer may have in flight to this side however many
	// streams are busy: windows grow only out of what it has left, and
	// streams this side opens start below DefaultStreamRecvBuffer
	// (down to minOpenWindow) once it runs short. 0 leaves only the
	// per-stream cap.
	RecvBudget uint32
	// KeepAlive is the PING interval (RTT measurement + dead-peer
	// detection). 0 selects DefaultKeepAlive; negative disables
	// keep-alives entirely (RTT is then never measured and windows
	// do not auto-tune).
	KeepAlive time.Duration
	// DisableEarlyPadding turns off the random padding of each
	// stream's first frames (anti TLS-in-TLS fingerprinting; see
	// Stream.writeEarlyPadded). Benchmarks only — leave it on.
	DisableEarlyPadding bool
	// StallTimeout is the floor of the stall detector (see
	// keepAliveLoop); 0 selects DefaultStallTimeout.
	StallTimeout time.Duration
}

// Shaper is the subset of the mimicry interface the session needs.
// It is declared here as an interface (rather than importing the
// concrete type) to keep the session package free of a dependency
// on the dpi tree.
type Shaper interface {
	PadTarget(currentLen int) int
	NextDelay() time.Duration
}

// New constructs a Session over the given SecureChannel. The caller
// MUST start the dispatch loop with Run before opening or accepting
// streams.
func New(secure *SecureChannel, opts Options) *Session {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	maxWin := opts.MaxStreamWindow
	if maxWin == 0 {
		maxWin = MaxStreamRecvBuffer
	}
	keepAlive := opts.KeepAlive
	if keepAlive == 0 {
		keepAlive = DefaultKeepAlive
	}
	s := &Session{
		secure:     secure,
		role:       opts.Role,
		logger:     logger,
		shaper:     opts.Shaper,
		streams:    make(map[uint32]*Stream),
		incoming:   make(chan *Stream, 64),
		closed:     make(chan struct{}),
		maxWindow:  maxWin,
		recvBudget: int64(opts.RecvBudget),
		keepAlive:  keepAlive,
		noEarlyPad: opts.DisableEarlyPadding,
		stallFloor: cmp.Or(opts.StallTimeout, DefaultStallTimeout),
		start:      time.Now(),
	}
	switch opts.Role {
	case RoleClient:
		s.nextOutbound.Store(1) // odd
	case RoleServer:
		s.nextOutbound.Store(2) // even, non-zero
	}
	return s
}

// Run drives the session's frame dispatcher. It blocks until the
// underlying transport returns an error (including io.EOF on a
// graceful peer close) or the session is explicitly closed. The
// returned error is the cause; nil is returned on a clean close.
//
// Run also starts the keep-alive loop (see Options.KeepAlive).
func (s *Session) Run() error {
	if s.keepAlive > 0 {
		go s.keepAliveLoop()
	}
	var f frame.Frame
	for {
		buf, plain, err := s.secure.recvRecord()
		if err != nil {
			s.shutdown(err)
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		s.lastRecv.Store(int64(time.Since(s.start)))
		s.bytesIn.Add(int64(len(buf)) + 4)
		if _, err := frame.Parse(plain, &f); err != nil {
			bufpool.Put(buf)
			err = fmt.Errorf("decode frame: %w", err)
			s.shutdown(err)
			return err
		}
		kept, err := s.dispatch(&f, buf)
		if !kept {
			bufpool.Put(buf)
		}
		if err != nil {
			s.shutdown(err)
			return err
		}
	}
}

// RTT returns the smoothed round-trip time measured by keep-alive
// PINGs, or 0 before the first sample.
func (s *Session) RTT() time.Duration { return time.Duration(s.srtt.Load()) }

// StreamCount is how many streams the session has open.
func (s *Session) StreamCount() int {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	return len(s.streams)
}

// RecvQueued is how many received stream bytes wait, across all
// streams, for their readers: the session's receive memory.
func (s *Session) RecvQueued() int64 { return s.rxHeld.Load() }

// Cipher reports the negotiated transport AEAD.
func (s *Session) Cipher() crypto.TransportCipher { return s.secure.Cipher() }

// NumStreams reports how many streams are currently open.
func (s *Session) NumStreams() int {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	return len(s.streams)
}

// Done is closed when the session has shut down.
func (s *Session) Done() <-chan struct{} { return s.closed }

// keepAliveLoop PINGs the peer immediately (seeding the RTT estimate
// that window auto-tuning needs) and then every keepAlive interval,
// tearing the session down if the peer has gone silent. Every peer —
// including releases that predate this loop — answers PING with a
// PONG echoing the payload, so this is wire-compatible.
func (s *Session) keepAliveLoop() {
	// Two clocks: the periodic keep-alive PING, and a 1 s stall check.
	//
	// Stall detection targets paths that die silently mid-session —
	// above all the TSPU "16-20 KB block", which lets the first ~16 KB
	// of a TCP connection to a blacklisted ASN through and then drops
	// every packet. If we have queued frames since the last record we
	// received, and nothing has arrived for stallAfter, we PING; a
	// live peer's dispatcher answers within an RTT even when its
	// streams are idle. No answer within another stallAfter = dead
	// path, torn down in seconds instead of keepAliveMisses intervals.
	ka := time.NewTicker(s.keepAlive)
	defer ka.Stop()
	chk := time.NewTicker(time.Second)
	defer chk.Stop()
	var probeAt time.Duration // 0 = no stall probe outstanding
	var quietAt time.Duration // lastRecv when the last probe round ended
	if err := s.sendPing(); err != nil {
		return
	}
	for {
		select {
		case <-s.closed:
			return
		case <-ka.C:
			if err := s.sendPing(); err != nil {
				return
			}
			silent := time.Since(s.start) - time.Duration(s.lastRecv.Load())
			if silent > keepAliveMisses*s.keepAlive {
				s.die(ErrKeepAliveTimeout, "session keep-alive timeout", silent)
				return
			}
		case <-chk.C:
			now := time.Since(s.start)
			lastRecv := time.Duration(s.lastRecv.Load())
			lastSend := s.secure.lastQueued(s.start)
			stallAfter := max(4*s.RTT(), s.stallFloor)
			// Probe after (a) frames we queued got no reply, or (b) any
			// inbound activity followed by silence — a download cut off
			// mid-flight, where we ourselves send nothing. One PING per
			// burst; an idle session is left alone until the keep-alive.
			switch {
			case probeAt != 0 && lastRecv >= probeAt:
				probeAt, quietAt = 0, lastRecv // answered: path alive
			case probeAt != 0 && now-probeAt > stallAfter:
				s.die(ErrStalled, "session stalled: peer stopped answering", now-lastRecv)
				return
			case probeAt == 0 && now-lastRecv > stallAfter && (lastSend > lastRecv || lastRecv > quietAt):
				probeAt = now
				_ = s.sendPing()
			}
		}
	}
}

// DefaultStallTimeout is the floor of the stall-detection timeout
// (the effective value is max(4×RTT, floor)).
const DefaultStallTimeout = 4 * time.Second

func (s *Session) die(cause error, msg string, silent time.Duration) {
	s.logger.Warn(msg, "silent_for", silent.Round(100*time.Millisecond),
		"bytes_received", s.bytesIn.Load())
	s.shutdown(cause)
	_ = s.secure.Close()
}

// ErrKeepAliveTimeout is the teardown cause when the peer has been
// completely silent for keepAliveMisses keep-alive intervals.
var ErrKeepAliveTimeout = errors.New("session: keep-alive timeout")

// ErrStalled is the session teardown cause when the peer stopped
// answering mid-session (see keepAliveLoop).
var ErrStalled = errors.New("session: path stalled (peer stopped answering)")

// CloseCause returns why the session shut down (nil while running or
// after a clean local Close).
func (s *Session) CloseCause() error {
	select {
	case <-s.closed:
		return s.closeErr
	default:
		return nil
	}
}

// BytesReceived is the total record bytes received on this session.
// A session that dies stalled after only a few KiB is the signature
// of the TSPU "16-20 KB" TCP block.
func (s *Session) BytesReceived() int64 { return s.bytesIn.Load() }

// sendPing emits a PING carrying our monotonic send timestamp; the
// PONG echo yields an RTT sample.
func (s *Session) sendPing() error {
	var p [8]byte
	binary.BigEndian.PutUint64(p[:], uint64(time.Since(s.start)))
	return s.secure.sendControl(frame.TypePing, 0, p[:])
}

func (s *Session) handlePong(f *frame.Frame) {
	if len(f.Payload) != 8 {
		return
	}
	sent := time.Duration(binary.BigEndian.Uint64(f.Payload))
	sample := time.Since(s.start) - sent
	if sample < 0 || sample > time.Minute {
		return // not one of ours, or garbage
	}
	// Zero is a real sample below the clock's resolution (Go's monotonic
	// clock ticks every 0.5–15.6 ms on Windows, so a LAN or loopback
	// round trip often reads 0). Keep it non-zero: srtt 0 means "no
	// sample yet" to every reader.
	sample = max(sample, 1)
	old := s.srtt.Load()
	if old == 0 {
		s.srtt.Store(int64(sample))
		return
	}
	// RFC 6298 EWMA, alpha = 1/8.
	s.srtt.Store(old - old/8 + int64(sample)/8)
}

// dispatch routes one frame. buf is the pooled record buffer the
// frame aliases; kept reports whether ownership of buf moved to a
// stream's receive queue.
func (s *Session) dispatch(f *frame.Frame, buf []byte) (kept bool, err error) {
	switch f.Type {
	case frame.TypeStreamData:
		st := s.lookup(f.StreamID)
		if st == nil {
			// Peer sent data on a stream we have already torn down.
			// Best-effort: ignore.
			return false, nil
		}
		return st.deliver(buf, f.Payload, f.Flags&frame.FlagEndStream != 0), nil
	case frame.TypeWindowUpdate:
		return false, s.handleWindowUpdate(f)
	case frame.TypeStreamOpen:
		return false, s.handleStreamOpen(f)
	case frame.TypeStreamClose:
		if st := s.lookup(f.StreamID); st != nil {
			st.deliver(nil, nil, true)
		}
		return false, nil
	case frame.TypePing:
		return false, s.secure.sendControl(frame.TypePong, 0, f.Payload)
	case frame.TypePong:
		s.handlePong(f)
		return false, nil
	case frame.TypeControl:
		// Capability / rekey ops land here. Phase 1 ignores them.
		return false, nil
	case frame.TypePaddingOnly:
		return false, nil
	default:
		return false, fmt.Errorf("unknown frame type %s", f.Type)
	}
}

func (s *Session) handleStreamOpen(f *frame.Frame) error {
	payload, err := frame.DecodeStreamOpen(f.Payload)
	if err != nil {
		return fmt.Errorf("decode stream open: %w", err)
	}
	if !s.isPeerInitiatedID(f.StreamID) {
		return fmt.Errorf("stream open with locally-owned id %d", f.StreamID)
	}
	st := s.newStream(f.StreamID, payload.Target, payload.StreamType, payload.InitialWindow)
	s.streamsMu.Lock()
	if _, dup := s.streams[f.StreamID]; dup {
		s.streamsMu.Unlock()
		return fmt.Errorf("duplicate stream id %d", f.StreamID)
	}
	s.track(st)
	s.streamsMu.Unlock()

	select {
	case s.incoming <- st:
	case <-s.closed:
		return errors.New("session closed")
	}
	return nil
}

func (s *Session) handleWindowUpdate(f *frame.Frame) error {
	if len(f.Payload) < 4 {
		return errors.New("decode window update: short payload")
	}
	inc := binary.BigEndian.Uint32(f.Payload)
	if inc == 0 {
		return errors.New("decode window update: zero increment")
	}
	if st := s.lookup(f.StreamID); st != nil {
		st.addCredit(inc)
	}
	return nil
}

// OpenStream initiates a new reliable (TCP-like) stream toward target.
// For UDP relay use OpenStreamWithType with StreamTypeDatagram.
func (s *Session) OpenStream(ctx context.Context, target frame.Address) (*Stream, error) {
	return s.OpenStreamWithType(ctx, target, frame.StreamTypeReliable)
}

// OpenStreamWithType initiates a stream of the given substrate kind.
// Reliable streams behave as ordered byte pipes (TCP CONNECT). Datagram
// streams carry len-prefixed UDP datagrams that the remote forward
// server relays via net.DialUDP.
func (s *Session) OpenStreamWithType(ctx context.Context, target frame.Address, streamType frame.StreamType) (*Stream, error) {
	return s.OpenStreamFull(ctx, target, streamType, s.openWindow())
}

// minOpenWindow is the smallest window a stream opens with when the
// receive budget runs short: enough to start a flow, which grows from
// there as the budget frees.
const minOpenWindow = 64 << 10

// openWindow is the receive window a stream this side opens starts
// with: DefaultStreamRecvBuffer, or what the receive budget has left
// down to minOpenWindow.
func (s *Session) openWindow() uint32 {
	if s.recvBudget == 0 {
		return DefaultStreamRecvBuffer
	}
	left := s.recvBudget - s.rxWindows.Load()
	return uint32(min(max(left, minOpenWindow), DefaultStreamRecvBuffer))
}

// OpenStreamFull is the variant that lets the caller (or test) pick
// a specific initial flow-control window. Production callers should
// use OpenStream / OpenStreamWithType which default to
// DefaultStreamRecvBuffer.
func (s *Session) OpenStreamFull(ctx context.Context, target frame.Address, streamType frame.StreamType, initialWindow uint32) (*Stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if streamType == 0 {
		streamType = frame.StreamTypeReliable
	}
	if initialWindow == 0 {
		initialWindow = DefaultStreamRecvBuffer
	}
	id := s.allocateOutboundID()

	open := &frame.StreamOpenPayload{
		StreamType:    streamType,
		InitialWindow: initialWindow,
		Target:        target,
	}
	openPayload, err := open.Encode()
	if err != nil {
		return nil, err
	}
	st := s.newStream(id, target, streamType, initialWindow)

	s.streamsMu.Lock()
	s.track(st)
	s.streamsMu.Unlock()

	if err := s.secure.sendFrame(frame.TypeStreamOpen, 0, id, openPayload, 0); err != nil {
		s.removeStream(id)
		return nil, fmt.Errorf("send stream open: %w", err)
	}
	return st, nil
}

// AcceptStream blocks until the peer opens a new stream toward this
// session, or until ctx is cancelled, or the session is closed.
func (s *Session) AcceptStream(ctx context.Context) (*Stream, error) {
	select {
	case st := <-s.incoming:
		return st, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.closed:
		if s.closeErr != nil {
			return nil, s.closeErr
		}
		return nil, io.EOF
	}
}

// Close shuts the session down: tears down all live streams, closes
// the underlying secure channel, and unblocks any pending Accept.
func (s *Session) Close() error {
	s.shutdown(nil)
	return s.secure.Close()
}

func (s *Session) shutdown(cause error) {
	s.closeOnce.Do(func() {
		s.closeErr = cause
		close(s.closed)
		s.streamsMu.Lock()
		live := make([]*Stream, 0, len(s.streams))
		for _, st := range s.streams {
			live = append(live, st)
		}
		s.streamsMu.Unlock()
		for _, st := range live {
			st.abort(cause)
		}
	})
}

func (s *Session) lookup(id uint32) *Stream {
	s.streamsMu.Lock()
	defer s.streamsMu.Unlock()
	return s.streams[id]
}

func (s *Session) removeStream(id uint32) {
	s.streamsMu.Lock()
	st := s.streams[id]
	delete(s.streams, id)
	s.streamsMu.Unlock()
	if st != nil {
		st.releaseWindow()
	}
}

// track registers st and counts its receive window against the
// budget. The caller holds streamsMu.
func (s *Session) track(st *Stream) {
	s.streams[st.id] = st
	s.rxWindows.Add(int64(st.rxWindow))
}

// reserveGrowth takes up to want bytes of window growth from the
// receive budget and returns how much it took.
func (s *Session) reserveGrowth(want uint32) uint32 {
	if s.recvBudget == 0 {
		return want
	}
	for {
		held := s.rxWindows.Load()
		take := min(int64(want), s.recvBudget-held)
		if take <= 0 {
			return 0
		}
		if s.rxWindows.CompareAndSwap(held, held+take) {
			return uint32(take)
		}
	}
}

func (s *Session) allocateOutboundID() uint32 {
	// Streams are spaced by two so client (odd) and server (even)
	// allocators never collide. ID 0 is reserved for session-scope
	// frames.
	return s.nextOutbound.Add(2) - 2
}

func (s *Session) isPeerInitiatedID(id uint32) bool {
	if id == 0 {
		return false
	}
	switch s.role {
	case RoleClient:
		return id%2 == 0 // server-allocated IDs are even
	case RoleServer:
		return id%2 == 1 // client-allocated IDs are odd
	}
	return false
}

func (s *Session) newStream(id uint32, target frame.Address, streamType frame.StreamType, initialWindow uint32) *Stream {
	if streamType == 0 {
		streamType = frame.StreamTypeReliable
	}
	if initialWindow == 0 {
		initialWindow = DefaultStreamRecvBuffer
	}
	// The receive window is the opener's advertised value, clamped
	// to our auto-tuning ceiling: memory is lazily allocated now, so
	// an absurd InitialWindow from a hostile peer must not translate
	// into a licence to park gigabytes in our queue.
	rxWindow := min(initialWindow, max(s.maxWindow, DefaultStreamRecvBuffer))
	st := &Stream{
		id:         id,
		sess:       s,
		target:     target,
		streamType: streamType,
		rxWindow:   rxWindow,
		txCredit:   int64(initialWindow),
		txInitial:  initialWindow,
	}
	st.rxq.held = &s.rxHeld
	st.rxCond.L = &st.rxMu
	st.txCreditCond.L = &st.txMu
	return st
}
