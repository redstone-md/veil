package panel

import (
	"crypto/tls"
	"net"
	"path/filepath"
	"testing"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

func selfSigned(t *testing.T, secretPath, publicURL string) (*tls.Config, string) {
	t.Helper()
	cfg, pin, err := LoadTLS(TLSOptions{PublicURL: publicURL, SecretPath: secretPath})
	if err != nil {
		t.Fatal(err)
	}
	return cfg, pin
}

func TestSelfSignedKeyStableAcrossRestarts(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "panel.key")

	cfg1, pin1 := selfSigned(t, secret, "https://203.0.113.7")
	cfg2, pin2 := selfSigned(t, secret, "https://203.0.113.7")

	if pin1 == "" || pin1 != pin2 {
		t.Fatalf("pin changed across restarts: %q then %q", pin1, pin2)
	}
	if string(cfg1.Certificates[0].Certificate[0]) == string(cfg2.Certificates[0].Certificate[0]) {
		t.Fatal("certificate should be rebuilt on each start")
	}

	// The pin must be what a node's pin check computes for the served leaf.
	verify := panelsync.Credential{PinSHA256: pin1}.TLSConfig().VerifyPeerCertificate
	if err := verify(cfg2.Certificates[0].Certificate, nil); err != nil {
		t.Fatalf("node pin check rejects the served certificate: %v", err)
	}
}

func TestSelfSignedCertNamesTheHost(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "panel.key")

	ipCfg, _ := selfSigned(t, secret, "https://203.0.113.7:8443")
	leaf := ipCfg.Certificates[0].Leaf
	if len(leaf.IPAddresses) != 1 || !leaf.IPAddresses[0].Equal(net.ParseIP("203.0.113.7")) {
		t.Fatalf("IP SAN = %v", leaf.IPAddresses)
	}

	nameCfg, _ := selfSigned(t, secret, "https://panel.example")
	leaf = nameCfg.Certificates[0].Leaf
	if leaf.Subject.CommonName != "panel.example" || len(leaf.DNSNames) != 1 || leaf.DNSNames[0] != "panel.example" {
		t.Fatalf("CN=%q DNS=%v", leaf.Subject.CommonName, leaf.DNSNames)
	}
}

func TestCertFlagsComeAsAPair(t *testing.T) {
	for _, o := range []TLSOptions{{CertFile: "c.pem"}, {KeyFile: "k.pem"}} {
		o.PublicURL = "https://panel.example"
		if _, _, err := LoadTLS(o); err == nil {
			t.Fatalf("%+v: want an error for half a cert pair", o)
		}
	}
}

// Join tokens carry the public URL and nodes send their secrets to it, so it
// must be https: a plain-HTTP URL would also never reach the TLS listener.
func TestPublicURLMustBeHTTPS(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "panel.key")
	for _, u := range []string{"http://panel.example", "panel.example:443", "ftp://panel.example"} {
		if _, _, err := LoadTLS(TLSOptions{PublicURL: u, SecretPath: secret}); err == nil {
			t.Errorf("--public-url %q accepted", u)
		}
	}
}
