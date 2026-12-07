package panelsync

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Credential is what a node keeps after joining a panel.
type Credential struct {
	URL        string `json:"url"`
	PinSHA256  string `json:"pin_sha256,omitempty"`
	NodeID     string `json:"node_id"`
	NodeSecret string `json:"node_secret"`
}

// LoadCredential reads a credential file. A missing file yields an error
// satisfying errors.Is(err, os.ErrNotExist).
func LoadCredential(path string) (Credential, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Credential{}, err
	}
	var c Credential
	if err := json.Unmarshal(b, &c); err != nil {
		return Credential{}, err
	}
	return c, nil
}

// Save writes the credential with mode 0600 via a temp file and rename, so a
// crash never leaves a partial file.
func (c Credential) Save(path string) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".panel-cred-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after a successful rename
	if err := tmp.Chmod(0o600); err != nil && !errors.Is(err, os.ErrInvalid) {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// TLSConfig verifies the panel by certificate pin when one is set, else by
// system roots.
func (c Credential) TLSConfig() *tls.Config {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if c.PinSHA256 == "" {
		return cfg
	}
	// The pin replaces chain verification: skip the default check and compare
	// the leaf's public key hash instead. Hex compares in lower case: a pin
	// in capitals names the same key.
	want := []byte(strings.ToLower(c.PinSHA256))
	cfg.InsecureSkipVerify = true
	cfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
		if len(rawCerts) == 0 {
			return errors.New("panel presented no certificate")
		}
		leaf, err := x509.ParseCertificate(rawCerts[0])
		if err != nil {
			return err
		}
		sum := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
		if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), want) != 1 {
			return errors.New("panel certificate does not match the pinned key")
		}
		return nil
	}
	return cfg
}
