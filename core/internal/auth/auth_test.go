// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	keyA = "pV3m0bZf7bQ2b5Hq3m2l8m4Q0f6m7p8q9r0s1t2u3v4="
	keyB = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
)

func TestFileBackendHotReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "authorized_keys")
	if err := os.WriteFile(path, []byte("# comment\n"+keyA+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fb, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := fb.Verify(ctx, keyA); err != nil {
		t.Fatalf("keyA: %v", err)
	}
	if _, err := fb.Verify(ctx, keyB); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("keyB before reload: %v", err)
	}

	if err := os.WriteFile(path, []byte(keyA+"\n"+keyB+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fb.mu.Lock()
	fb.checkedAt = time.Time{} // skip the 1 s stat throttle
	fb.mu.Unlock()
	if _, err := fb.Verify(ctx, keyB); err != nil {
		t.Fatalf("keyB after reload: %v", err)
	}

	// A broken file keeps the previous key set.
	if err := os.WriteFile(path, []byte("not base64 !!!\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fb.mu.Lock()
	fb.checkedAt = time.Time{}
	fb.mu.Unlock()
	if _, err := fb.Verify(ctx, keyA); err != nil {
		t.Fatalf("keyA after bad reload: %v", err)
	}
}
