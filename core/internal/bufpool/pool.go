// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package bufpool implements a tiered, allocation-free sync.Pool of
// []byte slices.
//
// Rather than a single pool shared across allocations of wildly
// different sizes (which makes the runtime keep large slices alive
// when callers wanted small ones), the pool keeps a fan of
// power-of-two size classes from 512 B to 4 MiB. Get rounds up to
// the next class in O(1) (one bits.Len call); Put returns the slice
// to its class.
//
// The pools store the slice's backing-array pointer (*byte) rather
// than the []byte itself. Boxing a pointer into an interface does not
// allocate, so a Get/Put round trip is completely allocation-free —
// unlike the classic `pool.Put(b)` pattern, which heap-allocates a
// 24-byte slice header on every Put (staticcheck SA6002).
//
// Hot paths: SecureChannel record buffers (~16 KiB), the session
// write-coalescing buffer (64-512 KiB), stream receive chunks, the
// relay copy buffers in forward/proxy, and datagram framing.
package bufpool

import (
	"math/bits"
	"sync"
	"unsafe"
)

const (
	minShift = 9  // 512 B smallest class
	maxShift = 22 // 4 MiB largest class
	numTiers = maxShift - minShift + 1
)

var pools [numTiers]sync.Pool

// classFor returns the pool index whose size is the smallest power of
// two >= size, or -1 when size exceeds the largest class.
func classFor(size int) int {
	if size <= 1<<minShift {
		return 0
	}
	shift := bits.Len(uint(size - 1))
	if shift > maxShift {
		return -1
	}
	return shift - minShift
}

// Get returns a slice with len == size and cap == the size class
// (the next power of two, minimum 512). The contents are NOT zeroed:
// recycled buffers carry stale bytes, so callers must overwrite
// everything they later read.
//
// Sizes larger than the biggest class are allocated directly; Put
// silently drops them.
func Get(size int) []byte {
	idx := classFor(size)
	if idx < 0 {
		return make([]byte, size)
	}
	if p, ok := pools[idx].Get().(*byte); ok && p != nil {
		return unsafe.Slice(p, 1<<(idx+minShift))[:size]
	}
	return make([]byte, size, 1<<(idx+minShift))
}

// Put returns a slice to the pool. Slices whose capacity is not an
// exact size class (i.e. that did not come from Get) are dropped to
// the GC, so it is always safe — if pointless — to Put a foreign
// slice. The caller MUST NOT touch b after Put.
//
// Safe to call with nil (no-op).
func Put(b []byte) {
	c := cap(b)
	if c < 1<<minShift || c&(c-1) != 0 {
		return
	}
	idx := bits.Len(uint(c)) - 1 - minShift
	if idx < 0 || idx >= numTiers {
		return
	}
	pools[idx].Put(unsafe.SliceData(b[:c]))
}

// Tiers returns the configured bucket sizes for diagnostics + tests.
func Tiers() []int {
	out := make([]int, numTiers)
	for i := range out {
		out[i] = 1 << (i + minShift)
	}
	return out
}
