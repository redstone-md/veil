package panelsync

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCredentialSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panel.json")
	if _, err := LoadCredential(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: got %v, want ErrNotExist", err)
	}
	want := Credential{URL: "https://p", PinSHA256: "ab", NodeID: "n1", NodeSecret: "sec"}
	if err := want.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := LoadCredential(path)
	if err != nil || got != want {
		t.Fatalf("got %+v, %v; want %+v", got, err, want)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("mode %v, want 0600", mode)
		}
	}
}

func TestTLSConfigPinRejectsOtherCert(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()

	sum := sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)
	good := Credential{URL: srv.URL, PinSHA256: hex.EncodeToString(sum[:])}
	bad := Credential{URL: srv.URL, PinSHA256: hex.EncodeToString(make([]byte, sha256.Size))}

	get := func(c Credential) error {
		client := &http.Client{Transport: &http.Transport{TLSClientConfig: c.TLSConfig()}}
		resp, err := client.Get(srv.URL)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}
	if err := get(good); err != nil {
		t.Fatalf("matching pin: %v", err)
	}
	if err := get(bad); err == nil {
		t.Fatal("wrong pin connected")
	}
}

// Hex is case-insensitive, and so is the node's notion of the same panel: a
// pin typed in capitals still matches the certificate.
func TestTLSConfigPinIgnoresCase(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)
	verify := Credential{PinSHA256: strings.ToUpper(hex.EncodeToString(sum[:]))}.TLSConfig().VerifyPeerCertificate
	if err := verify([][]byte{srv.Certificate().Raw}, nil); err != nil {
		t.Fatalf("upper-case pin: %v", err)
	}
}

func TestTLSConfigWithoutPinUsesSystemRoots(t *testing.T) {
	cfg := Credential{}.TLSConfig()
	if cfg.InsecureSkipVerify || cfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}
