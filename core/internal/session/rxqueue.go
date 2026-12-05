// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"sync/atomic"

	"github.com/redstone-md/veil/core/internal/bufpool"
)

// rxChunk is one queued slice of received stream data. buf is the
// pooled allocation that backs data and goes back to bufpool once
// data has been fully consumed.
type rxChunk struct {
	buf  []byte
	data []byte
	// appendable marks a private copy chunk whose spare capacity may
	// absorb further small payloads (data always ends at the chunk's
	// high-water mark, so append extends it in place).
	appendable bool
}

// smallChunkSize is the allocation used to coalesce small payloads.
const smallChunkSize = 4 * 1024

// rxQueue is the per-stream receive buffer: a FIFO of chunks with no
// fixed capacity. It replaces the earlier pre-allocated ring, which
// pinned the full 256 KiB window per stream from the moment the
// stream opened — 50 MiB for a browser with 200 idle keep-alive
// connections. The queue holds memory only for bytes actually
// waiting to be read, and returns it to the pool as they drain.
//
// Large payloads (at least half of their record buffer) are queued
// zero-copy: the decrypted record buffer itself becomes the chunk.
// Small payloads are copied into shared 4 KiB chunks, which bounds
// the memory overhead of a peer sending many tiny frames to ~2x the
// advertised window.
//
// No internal locking; the owning Stream serialises access via rxMu.
type rxQueue struct {
	chunks []rxChunk
	head   int
	size   int // unread bytes across all chunks

	// held, when set, is the session's count of unread bytes across
	// all its streams' queues; the queue keeps its share in it.
	held *atomic.Int64
}

// grow adds d (negative to shrink) to the unread byte count.
func (q *rxQueue) grow(d int) {
	q.size += d
	if q.held != nil {
		q.held.Add(int64(d))
	}
}

// push queues payload (which aliases rec). Returns true when the
// queue took ownership of rec.
func (q *rxQueue) push(rec, payload []byte) bool {
	q.grow(len(payload))
	if rec != nil && len(payload)*2 >= cap(rec) {
		q.chunks = append(q.chunks, rxChunk{buf: rec, data: payload})
		return true
	}
	if n := len(q.chunks); n > q.head {
		t := &q.chunks[n-1]
		if t.appendable && cap(t.data)-len(t.data) >= len(payload) {
			t.data = append(t.data, payload...)
			return false
		}
	}
	b := bufpool.Get(max(len(payload), smallChunkSize))
	q.chunks = append(q.chunks, rxChunk{buf: b, data: append(b[:0], payload...), appendable: true})
	return false
}

// read copies up to len(p) queued bytes into p.
func (q *rxQueue) read(p []byte) int {
	n := 0
	for n < len(p) && q.head < len(q.chunks) {
		c := &q.chunks[q.head]
		m := copy(p[n:], c.data)
		c.data = c.data[m:]
		n += m
		if len(c.data) == 0 {
			bufpool.Put(c.buf)
			q.drop()
		}
	}
	q.grow(-n)
	return n
}

// pop removes and returns the head chunk; the caller now owns its
// buffer. Must only be called when size > 0.
func (q *rxQueue) pop() rxChunk {
	c := q.chunks[q.head]
	q.grow(-len(c.data))
	q.drop()
	return c
}

// drop discards the head chunk slot (not its buffer).
func (q *rxQueue) drop() {
	q.chunks[q.head] = rxChunk{}
	q.head++
	switch {
	case q.head == len(q.chunks):
		q.chunks = q.chunks[:0]
		q.head = 0
		if cap(q.chunks) > 64 {
			q.chunks = nil // don't pin a large slot array on an idle stream
		}
	case q.head >= 32 && q.head*2 >= len(q.chunks):
		k := copy(q.chunks, q.chunks[q.head:])
		clear(q.chunks[k:])
		q.chunks = q.chunks[:k]
		q.head = 0
	}
}

// release returns every queued buffer to the pool.
func (q *rxQueue) release() {
	for i := q.head; i < len(q.chunks); i++ {
		bufpool.Put(q.chunks[i].buf)
	}
	q.chunks = nil
	q.head = 0
	q.grow(-q.size)
}
