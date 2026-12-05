// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package crypto

import "testing"

func TestAESGCMThroughputMeasuresOnce(t *testing.T) {
	first := AESGCMThroughput()
	if first <= 0 {
		t.Fatalf("AESGCMThroughput() = %d, want a positive MB/s figure", first)
	}
	if again := AESGCMThroughput(); again != first {
		t.Fatalf("second call = %d, want the cached %d", again, first)
	}
}
