// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"errors"
	"io"
	mrand "math/rand/v2"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redstone-md/veil/core/internal/bufpool"
	"github.com/redstone-md/veil/core/internal/frame"
)

// Stream is one end of a logical bidirectional byte channel
// multiplexed onto a Session.
//
// Read returns io.EOF once the peer has closed its send side and the
// receive buffer has drained. Write returns ErrStreamClosed once the
// local close-on-send side has fired.
//
// Stream implements io.WriterTo and io.ReaderFrom, so io.Copy in
// either direction moves data without an intermediate copy buffer:
// WriteTo hands received record buffers straight to the destination
// writer (vectored when several are queued), and ReadFrom feeds a
// pooled buffer into the batched write path.
type Stream struct {
	id         uint32
	sess       *Session
	target     frame.Address
	streamType frame.StreamType // Reliable (TCP-like) or Datagram (UDP relay)

	// Receive side. rxq holds received payload chunks; its byte size
	// never exceeds rxWindow because the peer may not send past the
	// credit we granted. Memory is allocated on demand — an idle
	// stream owns no receive buffer at all.
	rxMu       sync.Mutex
	rxCond     sync.Cond
	rxq        rxQueue
	rxFin      bool // peer has signalled END_STREAM / STREAM_CLOSE
	rxErr      error
	rxWindow   uint32 // total receive window currently advertised
	rxConsumed uint32 // bytes consumed since last WINDOW_UPDATE
	rxGrowth   uint32 // window growth not yet announced
	rxGrown    uint32 // window growth taken from the session's budget
	rxBase     uint32 // initial window: regrowth up to it is not budgeted
	rxShrink   uint32 // window still to withhold from consumed credit
	rxGone     bool   // removed from the session: its window grows no more
	rxDropped  bool   // CloseRead: no reader, received data is discarded
	// Auto-tuning epoch: start time, bytes consumed since, and the
	// smallest queue a read left behind (0: the reader caught up).
	rxEpoch      time.Time
	rxEpochBytes uint32
	rxEpochLow   uint32

	// Scratch for vectored WriteTo; only touched by the (single)
	// reader goroutine, kept on the heap-allocated Stream so building
	// the iovec doesn't allocate per call.
	wvec  [maxWriteVec][]byte
	wbufs [maxWriteVec][]byte
	wnb   net.Buffers

	// Send side. txCredit tracks the bytes we may send before the
	// peer next bumps our window. Writes block on txCreditCond when
	// credit runs out.
	txMu         sync.Mutex
	txCreditCond sync.Cond
	txCredit     int64
	txInitial    uint32 // peer's initial window (silly-window floor cap)
	earlyFrames  int    // padded leading frames sent (writer goroutine only)
	txClosed     atomic.Bool

	// Deadlines (net.Conn semantics) — see SetReadDeadline.
	rdl deadline // guarded by rxMu
	wdl deadline // guarded by txMu
}

// deadline is a net.Conn-style deadline for a cond-based waiter: when
// it fires, the timer broadcasts the cond so the waiter re-checks.
type deadline struct {
	at    time.Time
	timer *time.Timer
}

func (d *deadline) expired() bool { return !d.at.IsZero() && !time.Now().Before(d.at) }

// set must be called with the cond's lock held.
func (d *deadline) set(t time.Time, mu *sync.Mutex, c *sync.Cond) {
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	d.at = t
	if t.IsZero() {
		return
	}
	if dur := time.Until(t); dur > 0 {
		d.timer = time.AfterFunc(dur, func() {
			mu.Lock()
			c.Broadcast()
			mu.Unlock()
		})
	}
	c.Broadcast()
}

// SetReadDeadline makes blocked and future Read/WriteTo calls fail
// with os.ErrDeadlineExceeded once t passes. Zero clears it.
func (s *Stream) SetReadDeadline(t time.Time) error {
	s.rxMu.Lock()
	s.rdl.set(t, &s.rxMu, &s.rxCond)
	s.rxMu.Unlock()
	return nil
}

// SetWriteDeadline bounds how long Write may wait for flow-control
// credit. (Sealing into the session's coalescing queue does not
// block on the network; transport back-pressure is session-wide.)
func (s *Stream) SetWriteDeadline(t time.Time) error {
	s.txMu.Lock()
	s.wdl.set(t, &s.txMu, &s.txCreditCond)
	s.txMu.Unlock()
	return nil
}

// SetDeadline sets both deadlines.
func (s *Stream) SetDeadline(t time.Time) error {
	_ = s.SetReadDeadline(t)
	return s.SetWriteDeadline(t)
}

// maxWriteVec bounds how many queued chunks WriteTo hands to one
// vectored write.
const maxWriteVec = 16

// maxWriteBatch caps how much of one Write call is sealed under a
// single secure-channel critical section. 64 KiB = one io.Copy-sized
// read becomes ~5 records and (uncontended) one transport Write.
const maxWriteBatch = 64 * 1024

// minUsefulCredit is the silly-window guard: a writer with more data
// than this waits for at least this much credit instead of dribbling
// out tiny frames as the window reopens byte by byte. It must stay
// well below half of any window in use (see Read's update threshold)
// or a sender could wait for credit the receiver never grants.
const minUsefulCredit = 2048

// errFlowControl marks a stream the peer overran.
var errFlowControl = errors.New("stream: peer exceeded flow-control window")

// Type reports whether the stream carries a reliable byte stream
// (TCP CONNECT semantics) or len-prefixed UDP datagrams. Forward
// servers branch on this to choose between net.DialTCP and a UDP
// relay.
func (s *Stream) Type() frame.StreamType { return s.streamType }

// ErrStreamClosed indicates an operation was attempted on a stream
// whose local side has already been closed.
var ErrStreamClosed = errors.New("stream: closed")

// ID returns the stream identifier (odd: client-initiated; even
// non-zero: server-initiated).
func (s *Stream) ID() uint32 { return s.id }

// Target returns the destination address advertised when the stream
// was opened. For locally-opened streams this is the address the
// caller passed to Session.OpenStream; for accepted streams this is
// the address received in the peer's STREAM_OPEN.
func (s *Stream) Target() frame.Address { return s.target }

// Read fills p with received bytes, blocking until at least one byte
// is available, the peer signals end-of-stream, or the stream is
// torn down by an error. Read is single-consumer: a stream MUST NOT
// be read from concurrently from multiple goroutines.
func (s *Stream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s.rxMu.Lock()
	for {
		if s.rxq.size > 0 {
			n := s.rxq.read(p)
			emit := s.consumedLocked(n)
			s.rxMu.Unlock()
			if emit > 0 {
				_ = s.sendWindowUpdate(emit)
			}
			return n, nil
		}
		if err := s.rxDoneLocked(); err != nil {
			s.rxMu.Unlock()
			return 0, err
		}
		if s.rdl.expired() {
			s.rxMu.Unlock()
			return 0, os.ErrDeadlineExceeded
		}
		s.rxCond.Wait()
	}
}

// rxDoneLocked reports the terminal condition of an empty receive
// queue: io.EOF after a clean peer close, the abort cause otherwise,
// or nil if more data may still arrive.
func (s *Stream) rxDoneLocked() error {
	if s.rxFin || s.rxDropped {
		return io.EOF
	}
	return s.rxErr
}

// WriteTo drains the stream into w until EOF, handing the received
// record buffers to w directly (no intermediate copy). When several
// chunks are queued they go out as one vectored write (writev on a
// *net.TCPConn). Implements io.WriterTo; returns nil on clean EOF.
func (s *Stream) WriteTo(w io.Writer) (int64, error) { return s.CopyTo(w, nil) }

// ErrCopyAborted is returned by CopyTo when its count hook vetoes
// further transfer (e.g. a quota was exhausted).
var ErrCopyAborted = errors.New("stream: copy aborted by hook")

// CopyTo is WriteTo with an optional accounting hook: count is called
// with the size of every batch before it is written to w, and a false
// return stops the copy with ErrCopyAborted. Unlike wrapping w in a
// counting writer, this keeps w's concrete type visible, so a
// *net.TCPConn destination still gets vectored writes.
func (s *Stream) CopyTo(w io.Writer, count func(n int) bool) (int64, error) {
	var total int64
	for {
		s.rxMu.Lock()
		for s.rxq.size == 0 {
			if err := s.rxDoneLocked(); err != nil {
				s.rxMu.Unlock()
				if errors.Is(err, io.EOF) {
					return total, nil
				}
				return total, err
			}
			if s.rdl.expired() {
				s.rxMu.Unlock()
				return total, os.ErrDeadlineExceeded
			}
			s.rxCond.Wait()
		}
		k, n := 0, 0
		for k < maxWriteVec && s.rxq.size > 0 {
			c := s.rxq.pop()
			s.wvec[k], s.wbufs[k] = c.data, c.buf
			n += len(c.data)
			k++
		}
		emit := s.consumedLocked(n)
		s.rxMu.Unlock()
		if emit > 0 {
			_ = s.sendWindowUpdate(emit)
		}
		if count != nil && !count(n) {
			for i := 0; i < k; i++ {
				bufpool.Put(s.wbufs[i])
				s.wvec[i], s.wbufs[i] = nil, nil
			}
			return total, ErrCopyAborted
		}

		var m int64
		var err error
		if k == 1 {
			var m1 int
			m1, err = w.Write(s.wvec[0])
			m = int64(m1)
		} else {
			s.wnb = s.wvec[:k]
			m, err = s.wnb.WriteTo(w)
			s.wnb = nil
		}
		total += m
		for i := 0; i < k; i++ {
			bufpool.Put(s.wbufs[i])
			s.wvec[i], s.wbufs[i] = nil, nil
		}
		if err != nil {
			return total, err
		}
	}
}

// ReadFrom copies r into the stream until EOF using a pooled buffer
// and the batched write path. Implements io.ReaderFrom; returns nil
// on clean EOF.
func (s *Stream) ReadFrom(r io.Reader) (int64, error) {
	buf := bufpool.Get(maxWriteBatch)
	defer bufpool.Put(buf)
	var total int64
	for {
		n, err := r.Read(buf)
		if n > 0 {
			m, werr := s.Write(buf[:n])
			total += int64(m)
			if werr != nil {
				return total, werr
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return total, nil
			}
			return total, err
		}
	}
}

// consumedLocked records n consumed bytes and decides whether to
// emit a WINDOW_UPDATE, returning its increment (0 = none).
//
// Updates are batched: one per quarter window consumed (as in
// quic-go), so a bulk transfer costs one tiny control frame per
// 64 KiB-4 MiB rather than one per data frame, while the sender still
// sees credit early enough to keep ~7/8 of the window in flight.
// This cannot starve a sender: with an empty queue the sender's
// remaining credit is window−unreported ≥ ¾·window, far above
// minUsefulCredit.
//
// Auto-tuning (after quic-go / HTTP/2 BDP estimation) follows the
// reader. An epoch spans half a window of consumption. If the reader
// caught up with the queue during it and it took under two smoothed
// RTTs, the window — not the application — is the bottleneck, so the
// window doubles (up to the session's MaxStreamWindow, and past its
// initial size only by what its RecvBudget has left) and the growth
// rides in the next update. If the queue never fell below half the
// window, the reader is the bottleneck however fast it reads, and a
// larger queue only holds memory: the window halves, down to
// minShrunkWindow, by withholding credit for bytes already consumed,
// so the peer never holds credit past the smaller window.
func (s *Stream) consumedLocked(n int) uint32 {
	s.rxConsumed += uint32(n)
	s.rxEpochBytes += uint32(n)
	s.rxEpochLow = min(s.rxEpochLow, uint32(s.rxq.size))
	if s.rxEpochBytes >= s.rxWindow/2 {
		now := time.Now()
		switch {
		case s.rxEpochLow == 0:
			s.rxShrink = 0
			s.growLocked(now)
		case s.rxEpochLow >= s.rxWindow/2:
			s.rxShrink = min(s.rxWindow/2, s.rxWindow-min(s.rxWindow, minShrunkWindow))
		}
		s.rxEpoch = now
		s.rxEpochBytes = 0
		s.rxEpochLow = ^uint32(0)
	}
	if w := min(s.rxShrink, s.rxConsumed); w > 0 {
		back := min(w, s.rxGrown)
		s.rxShrink -= w
		s.rxConsumed -= w
		s.rxWindow -= w
		s.rxGrown -= back
		s.sess.rxGrown.Add(-int64(back))
	}
	if s.rxConsumed < s.rxWindow/4 && s.rxGrowth == 0 {
		return 0
	}
	emit := s.rxConsumed + s.rxGrowth
	s.rxConsumed, s.rxGrowth = 0, 0
	return emit
}

// Write packetises p into one or more STREAM_DATA frames and sends
// them in order over the session. Write is single-producer.
//
// Respects the per-stream send credit: a Write sends as much as the
// current credit allows (in batches of up to maxWriteBatch sealed
// under one lock) and blocks only when credit is exhausted. Credit is
// replenished by peer-emitted WINDOW_UPDATE frames.
//
// When the parent Session was constructed with a Shaper, every
// STREAM_DATA frame is padded up to the shaper's target plaintext
// size (PadTarget) before encryption, and the call sleeps for the
// shaper's NextDelay before issuing the underlying write.
func (s *Stream) Write(p []byte) (int, error) {
	if s.txClosed.Load() {
		return 0, ErrStreamClosed
	}
	shaper := s.sess.shaper
	written := 0
	for len(p) > 0 {
		want := min(len(p), maxWriteBatch)
		if shaper != nil {
			want = min(want, streamDataChunk)
		}
		floor := int64(min(want, minUsefulCredit, max(int(s.txInitial/2), 1)))
		s.txMu.Lock()
		for s.txCredit < floor {
			if s.txClosed.Load() {
				s.txMu.Unlock()
				return written, ErrStreamClosed
			}
			if s.wdl.expired() {
				s.txMu.Unlock()
				return written, os.ErrDeadlineExceeded
			}
			s.txCreditCond.Wait()
		}
		n := int(min(int64(want), s.txCredit))
		s.txCredit -= int64(n)
		s.txMu.Unlock()

		var err error
		switch {
		case shaper != nil:
			err = s.writeShaped(shaper, p[:n])
		case s.earlyFrames < earlyPadFrames && !s.sess.noEarlyPad:
			_, err = s.writeEarlyPadded(p[:n])
		default:
			err = s.sess.secure.sendData(s.id, p[:n], streamDataChunk)
		}
		if err != nil {
			return written, err
		}
		written += n
		p = p[n:]
	}
	return written, nil
}

// earlyPadFrames is how many leading STREAM_DATA frames per stream
// carry random padding (see writeEarlyPadded).
const earlyPadFrames = 6

// writeEarlyPadded sends p as STREAM_DATA frames of at most
// earlyChunk bytes, each with random padding, counting them against
// the stream's early-frame budget. Returns bytes of p consumed.
//
// Why: a tunnelled HTTPS connection begins with an inner TLS
// handshake whose message sizes (ClientHello ≈ 517-1800 B, the
// server's certificate flight, Finished) are well known. Without
// padding each inner message becomes one outer record of
// "inner size + 37 B", which is exactly the TLS-in-TLS signature
// DPI matches on. Padding the first few frames of every stream in
// both directions — and splitting them at a random boundary —
// decorrelates outer record sizes from the inner handshake at a cost
// of a few hundred bytes per connection. Old peers simply skip the
// padding (it is part of the VWP/1 frame format).
func (s *Stream) writeEarlyPadded(p []byte) (int, error) {
	sent := 0
	for len(p) > 0 && s.earlyFrames < earlyPadFrames {
		n := len(p)
		if n > 64 && mrand.IntN(3) == 0 {
			n = 32 + mrand.IntN(n-32) // random split point
		}
		n = min(n, streamDataChunk-earlyPadMax)
		pad := mrand.IntN(earlyPadMax + 1)
		if err := s.sess.secure.sendFrame(frame.TypeStreamData, 0, s.id, p[:n], pad); err != nil {
			return sent, err
		}
		s.earlyFrames++
		sent += n
		p = p[n:]
	}
	if len(p) > 0 {
		if err := s.sess.secure.sendData(s.id, p, streamDataChunk); err != nil {
			return sent, err
		}
		sent += len(p)
	}
	return sent, nil
}

// earlyPadMax caps the per-frame random padding of early frames.
const earlyPadMax = 1024

func (s *Stream) writeShaped(shaper Shaper, chunk []byte) error {
	pad := 0
	if target := shaper.PadTarget(len(chunk)); target-len(chunk) > 0 && target-len(chunk) <= frame.MaxPadding {
		pad = target - len(chunk)
	}
	if d := shaper.NextDelay(); d > 0 {
		time.Sleep(d)
	}
	return s.sess.secure.sendFrame(frame.TypeStreamData, 0, s.id, chunk, pad)
}

// Close signals end-of-stream to the peer and forbids further local
// writes. Reads may continue draining the receive buffer. The stream
// is fully removed from its session when both sides are closed.
func (s *Stream) Close() error {
	if s.txClosed.Swap(true) {
		return nil
	}
	// Wake any Write blocked waiting for credit so it returns
	// ErrStreamClosed instead of leaking forever.
	s.txMu.Lock()
	s.txCreditCond.Broadcast()
	s.txMu.Unlock()

	s.rxMu.Lock()
	allDone := s.rxFin || s.rxDropped
	stop := s.rxDropped && !s.rxFin && s.rxErr == nil
	s.rxMu.Unlock()
	var flags uint8
	if stop {
		flags = frame.FlagStopSending
	}
	err := s.sess.secure.sendFrame(frame.TypeStreamClose, flags, s.id, nil, 0)
	if allDone {
		s.sess.removeStream(s.id)
	}
	return err
}

// CloseRead tells the stream its reader is gone, as net.TCPConn's
// CloseRead does: queued bytes go back to the pool, data the peer
// still sends is dropped, Reads report io.EOF, and once the send side
// is closed too the stream leaves the session. A reader that gives up
// mid-transfer (the app closed its connection) would otherwise leave
// a full window queued for as long as the peer, stalled on that
// window, keeps its side open.
//
// Once both sides are closed while the peer is still sending, the
// STREAM_CLOSE carries FlagStopSending, so the peer stops too rather
// than wait for credit until the session ends.
func (s *Stream) CloseRead() error {
	s.rxMu.Lock()
	stop := !s.rxFin && !s.rxDropped && s.rxErr == nil
	s.rxDropped = true
	s.rxq.release()
	s.rxCond.Broadcast()
	s.rxMu.Unlock()
	if s.txClosed.Load() {
		if stop {
			_ = s.sess.secure.sendFrame(frame.TypeStreamClose, frame.FlagStopSending, s.id, nil, 0)
		}
		s.sess.removeStream(s.id)
	}
	return nil
}

// stopSending is the peer's FlagStopSending: it reads the stream no
// more, so writes fail with ErrStreamClosed instead of waiting for
// credit that will never come, and the stream, whose peer has closed
// both directions, leaves the session. Called by the dispatcher.
func (s *Stream) stopSending() {
	s.abortLocalTx()
	s.sess.removeStream(s.id)
}

// deliver queues payload on the stream's receive side and, if fin is
// true, marks the peer's send side as closed. Called by the session
// dispatcher with rec, the pooled record buffer payload aliases.
//
// It returns true when the stream took ownership of rec (zero-copy
// hand-off of a large payload); otherwise the caller still owns rec.
// deliver never blocks: the window bounds what the peer may send, and
// a peer that overruns it gets the stream aborted rather than being
// allowed to stall the shared dispatcher (head-of-line blocking).
func (s *Stream) deliver(rec, payload []byte, fin bool) (kept bool) {
	s.rxMu.Lock()
	if s.rxErr != nil || s.rxDropped || (s.rxFin && len(payload) > 0) {
		s.rxMu.Unlock()
		return false
	}
	overrun := false
	if len(payload) > 0 {
		if uint64(s.rxq.size)+uint64(len(payload)) > uint64(s.rxWindow) {
			overrun = true
			s.rxErr = errFlowControl
			s.rxq.release()
		} else {
			if s.rxEpoch.IsZero() {
				s.rxEpoch = time.Now()
			}
			kept = s.rxq.push(rec, payload)
		}
	}
	if fin {
		s.rxFin = true
	}
	s.rxCond.Signal()
	s.rxMu.Unlock()

	if overrun {
		s.sess.logger.Warn("stream flow-control violation; aborting stream", "stream", s.id)
		s.abortLocalTx()
		_ = s.sess.secure.sendControl(frame.TypeStreamClose, s.id, nil) // dispatcher: never flush here
		s.sess.removeStream(s.id)
		return false
	}
	if fin && s.txClosed.Load() {
		s.sess.removeStream(s.id)
	}
	return kept
}

// minShrunkWindow is the smallest window a reader that falls behind
// shrinks to: a quarter of the default, so its stream keeps moving.
const minShrunkWindow = DefaultStreamRecvBuffer / 4

// growLocked doubles the window if the epoch that ended at now took
// under two smoothed RTTs. Growth up to the initial window is free;
// past it, it comes out of the session's receive budget.
func (s *Stream) growLocked(now time.Time) {
	limit := s.sess.maxWindow
	if s.rxWindow >= limit || s.rxEpoch.IsZero() || s.rxGone {
		return
	}
	if rtt := s.sess.RTT(); rtt <= 0 || now.Sub(s.rxEpoch) >= 2*rtt {
		return
	}
	want := min(s.rxWindow, limit-s.rxWindow)
	free := min(want, s.rxBase-min(s.rxWindow, s.rxBase))
	grow := free + s.sess.reserveGrowth(want-free)
	s.rxWindow += grow
	s.rxGrowth += grow
	s.rxGrown += grow - free
}

// releaseGrowth hands the stream's window growth back to the session's
// receive budget once the stream is gone. A reader still draining it
// takes no more: what it took after this would never come back.
func (s *Stream) releaseGrowth() {
	s.rxMu.Lock()
	n := s.rxGrown
	s.rxGrown = 0
	s.rxGone = true
	s.rxMu.Unlock()
	s.sess.rxGrown.Add(-int64(n))
}

// addCredit is invoked by Session.handleWindowUpdate when the peer
// frees buffer space and tells us we may send more.
func (s *Stream) addCredit(inc uint32) {
	s.txMu.Lock()
	s.txCredit += int64(inc)
	s.txCreditCond.Broadcast()
	s.txMu.Unlock()
}

// sendWindowUpdate emits a WINDOW_UPDATE frame back to the peer
// telling it how much receive-buffer space we have freed (plus any
// auto-tuning growth).
func (s *Stream) sendWindowUpdate(inc uint32) error {
	var p [4]byte
	p[0], p[1], p[2], p[3] = byte(inc>>24), byte(inc>>16), byte(inc>>8), byte(inc)
	return s.sess.secure.sendFrame(frame.TypeWindowUpdate, 0, s.id, p[:], 0)
}

// abort tears the stream down with err: subsequent Reads drain what
// is already buffered and then report err (a stream whose peer had
// already sent END_STREAM keeps reporting io.EOF); further data is
// dropped. Called by the session on shutdown.
func (s *Stream) abort(err error) {
	if err == nil || errors.Is(err, io.EOF) {
		err = io.ErrClosedPipe
	}
	s.rxMu.Lock()
	if s.rxErr == nil {
		s.rxErr = err
	}
	s.rxCond.Broadcast()
	s.rxMu.Unlock()
	s.abortLocalTx()
}

func (s *Stream) abortLocalTx() {
	s.txClosed.Store(true)
	s.txMu.Lock()
	s.txCreditCond.Broadcast()
	s.txMu.Unlock()
}
