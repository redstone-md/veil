// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package update_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/redstone-md/veil/core/internal/update"
)

func TestChecksumVerifierSuccess(t *testing.T) {
	t.Parallel()
	blob := []byte("hello veil")
	sum := sha256.Sum256(blob)
	v := update.ChecksumVerifier{ExpectedHex: hex.EncodeToString(sum[:])}
	if err := v.Verify(blob); err != nil {
		t.Fatalf("verify: %v", err)
	}
}

func TestChecksumVerifierMismatch(t *testing.T) {
	t.Parallel()
	v := update.ChecksumVerifier{ExpectedHex: "deadbeef" + "00" + "ff"}
	if err := v.Verify([]byte("anything")); err == nil {
		t.Fatal("expected mismatch error")
	}
}

func TestReplaceRunsVerifiersBeforeWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "veil-fake")
	if err := os.WriteFile(target, []byte("ORIGINAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	failing := failingVerifier{}
	err := update.Replace(target, []byte("NEW"), failing)
	if err == nil {
		t.Fatal("expected verifier to reject")
	}
	got, _ := os.ReadFile(target)
	if string(got) != "ORIGINAL" {
		t.Fatalf("target overwritten despite verifier failure: %q", got)
	}
}

func TestReplaceWritesNewContent(t *testing.T) {
	if runtime.GOOS == "windows" {
		// On Windows Replace cannot overwrite a running .exe and
		// emits ErrPendingRestart even on success; the file is
		// renamed via .old. Walk through the rename outcome.
		dir := t.TempDir()
		target := filepath.Join(dir, "veil-fake.exe")
		if err := os.WriteFile(target, []byte("ORIGINAL"), 0o644); err != nil {
			t.Fatal(err)
		}
		err := update.Replace(target, []byte("NEW"))
		if !errors.Is(err, update.ErrPendingRestart) {
			t.Fatalf("expected ErrPendingRestart, got %v", err)
		}
		got, _ := os.ReadFile(target)
		if string(got) != "NEW" {
			t.Fatalf("target not updated: %q", got)
		}
		aside, _ := os.ReadFile(target + ".old")
		if string(aside) != "ORIGINAL" {
			t.Fatalf("aside not preserved: %q", aside)
		}
		return
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "veil-fake")
	if err := os.WriteFile(target, []byte("ORIGINAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := update.Replace(target, []byte("NEW"))
	if !errors.Is(err, update.ErrPendingRestart) {
		t.Fatalf("expected ErrPendingRestart, got %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "NEW" {
		t.Fatalf("target not updated: %q", got)
	}
}

type failingVerifier struct{}

func (failingVerifier) Verify(_ []byte) error {
	return errors.New("nope")
}

func TestCosignVerifierRefusesAMalformedBundle(t *testing.T) {
	t.Parallel()
	v := update.CosignVerifier{BundleJSON: []byte("{}"), Subject: "s", Issuer: "i"}
	if err := v.Verify([]byte("blob")); err == nil {
		t.Fatal("an empty bundle verified")
	}
}

// The fixtures are v0.8.1's checksums.txt and the legacy cosign bundle the
// release workflow published with it, checked against a snapshot of
// Sigstore's trusted root.
func TestCosignVerifierChecksAReleaseBundle(t *testing.T) {
	t.Parallel()
	bundle, err := os.ReadFile(filepath.Join("testdata", "checksums.txt.sigstore"))
	if err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(filepath.Join("testdata", "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	signed := update.CosignVerifier{
		BundleJSON:      bundle,
		Subject:         update.ReleaseSubject(update.DefaultRepo, "v0.8.1"),
		Issuer:          update.GitHubActionsIssuer,
		TrustedRootPath: filepath.Join("testdata", "trusted_root.json"),
	}
	if err := signed.Verify(blob); err != nil {
		t.Fatalf("the release's own signature: %v", err)
	}
	altered := append([]byte(nil), blob...)
	altered[0] ^= 1
	if err := signed.Verify(altered); err == nil {
		t.Fatal("an altered file verified")
	}
	other := signed
	other.Subject = update.ReleaseSubject(update.DefaultRepo, "v0.8.0")
	if err := other.Verify(blob); err == nil {
		t.Fatal("the signature of v0.8.1 verified as v0.8.0's")
	}
}

func TestIsNewer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		latest, current string
		newer, fails    bool
	}{
		{"v0.9.0", "v0.8.1", true, false},
		{"v0.8.1", "v0.8.1", false, false},
		{"v0.8.0", "v0.8.1", false, false},
		{"v0.10.0", "v0.9.0", true, false},
		{"v0.9.0", "v0.9.0-rc.1", true, false},
		{"v0.9.0-rc.1", "v0.9.0", false, false},
		{"0.9.0", "0.8.1", true, false},
		{"v0.9.0", "dev", false, true},
		{"v0.9.0", "", false, true},
		{"nightly", "v0.8.1", false, true},
	} {
		newer, err := update.IsNewer(tc.latest, tc.current)
		if newer != tc.newer || (err != nil) != tc.fails {
			t.Errorf("IsNewer(%q, %q) = %v, %v; want %v, failing %v", tc.latest, tc.current, newer, err, tc.newer, tc.fails)
		}
	}
}
