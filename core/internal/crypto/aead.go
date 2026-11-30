// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package crypto

import (
	"os"
	"runtime"
	"strings"

	"golang.org/x/sys/cpu"
)

// TransportCipher identifies the AEAD protecting VWP/1 records after
// the handshake. The handshake itself is always
// Noise_XK_25519_ChaChaPoly_BLAKE2s; the transport phase may switch to
// AES-256-GCM when both peers have hardware AES (see
// docs/PROTOCOL.md §3.4 "Transport cipher negotiation").
type TransportCipher uint8

const (
	// CipherChaChaPoly is the default and the only cipher a peer that
	// predates negotiation speaks.
	CipherChaChaPoly TransportCipher = iota
	// CipherAES256GCM is selected only when both sides advertise
	// hardware AES-GCM — 3-5x cheaper per byte than ChaCha20-Poly1305
	// on AES-NI / ARMv8-CE CPUs, slower on CPUs without it.
	CipherAES256GCM
)

func (c TransportCipher) String() string {
	switch c {
	case CipherAES256GCM:
		return "aes-256-gcm"
	default:
		return "chacha20-poly1305"
	}
}

// HasAESGCMHardware reports whether this CPU accelerates AES-GCM.
// The VEIL_CIPHER environment variable overrides detection:
// "chacha" never offers AES, "aes" always does (benchmarks / tests).
func HasAESGCMHardware() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("VEIL_CIPHER"))) {
	case "chacha", "chacha20", "chacha20-poly1305":
		return false
	case "aes", "aesgcm", "aes-256-gcm":
		return true
	}
	switch runtime.GOARCH {
	case "amd64", "386":
		return cpu.X86.HasAES && cpu.X86.HasPCLMULQDQ
	case "arm64":
		return cpu.ARM64.HasAES && cpu.ARM64.HasPMULL
	case "s390x":
		return cpu.S390X.HasAES && cpu.S390X.HasAESGCM
	case "ppc64le", "ppc64":
		return true // POWER8+ always has vector AES
	}
	return false
}
