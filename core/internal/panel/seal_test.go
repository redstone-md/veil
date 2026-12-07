package panel

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSealUnsealRoundTripAndTamper(t *testing.T) {
	secret := bytes.Repeat([]byte{1}, 32)
	plain := []byte("noise static private key")

	sealed, err := Seal(secret, plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, plain) {
		t.Fatal("sealed data contains the plaintext")
	}
	got, err := Unseal(secret, sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("round trip: %q, %v", got, err)
	}

	for i := range sealed {
		bad := bytes.Clone(sealed)
		bad[i] ^= 1
		if _, err := Unseal(secret, bad); err == nil {
			t.Fatalf("flipping byte %d went undetected", i)
		}
	}
	if _, err := Unseal(bytes.Repeat([]byte{2}, 32), sealed); err == nil {
		t.Fatal("wrong secret opened the data")
	}
	if _, err := Unseal(secret, sealed[:5]); err == nil {
		t.Fatal("truncated data opened")
	}
	if _, err := Seal(secret[:16], plain); err == nil {
		t.Fatal("short secret accepted")
	}
}

func TestLoadOrCreateSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "secret")
	first, err := LoadOrCreateSecret(path)
	if err != nil || len(first) != 32 {
		t.Fatalf("create: %d bytes, %v", len(first), err)
	}
	again, err := LoadOrCreateSecret(path)
	if err != nil || !bytes.Equal(first, again) {
		t.Fatalf("reload differs: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v, %v; want 0600", info.Mode().Perm(), err)
		}
	}
	if err := os.WriteFile(path, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateSecret(path); err == nil {
		t.Fatal("wrong-sized secret file accepted")
	}
}

// A key restored or copied with loose permissions is narrowed to its owner
// when the panel loads it: the sealing secret opens every stored user key,
// and the TLS key would let a local user impersonate the pinned panel.
func TestLoadedKeysAreRestrictedToTheOwner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are a Unix notion")
	}
	dir := t.TempDir()
	secret := filepath.Join(dir, "panel.key")
	if err := os.WriteFile(secret, bytes.Repeat([]byte{1}, secretSize), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateSecret(secret); err != nil {
		t.Fatal(err)
	}
	selfSigned(t, secret, "https://panel.example") // creates panel-tls.key
	tlsKey := filepath.Join(dir, selfSignedKeyFile)
	if err := os.Chmod(tlsKey, 0o640); err != nil {
		t.Fatal(err)
	}
	selfSigned(t, secret, "https://panel.example")
	for _, path := range []string{secret, tlsKey} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, %v; want 0600", path, info.Mode().Perm(), err)
		}
	}
}
