// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"sync"
	"time"
)

// AESGCMThroughput seals aesBenchBytes at a time for at least
// aesBenchMin: about 1 ms with hardware AES-GCM, a few ms on the
// software fallback.
const (
	aesBenchBytes = 256 << 10
	aesBenchMin   = time.Millisecond
)

// AESGCMThroughput reports how many MB/s this process seals with
// AES-256-GCM, measured once on first call. It shows whether the Go
// standard library (which TLS and the AES transport cipher use) runs
// AES-GCM in hardware on this device: GB/s when it does, tens of MB/s
// when it falls back to software.
var AESGCMThroughput = sync.OnceValue(func() int {
	block, err := aes.NewCipher(make([]byte, 32))
	if err != nil {
		return 0
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return 0
	}
	nonce := make([]byte, aead.NonceSize())
	buf := make([]byte, aesBenchBytes, aesBenchBytes+aead.Overhead())

	// Seal repeatedly until the clock has moved at least aesBenchMin, so
	// a coarse timer never yields a zero or wildly high figure.
	sealed := 0
	start := time.Now()
	for sealed == 0 || time.Since(start) < aesBenchMin {
		aead.Seal(buf[:0], nonce, buf[:aesBenchBytes], nil)
		sealed += aesBenchBytes
	}
	return int(float64(sealed) / time.Since(start).Seconds() / 1e6)
})
