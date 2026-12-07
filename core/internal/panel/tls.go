package panel

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/redstone-md/veil/core/internal/acme"
)

// TLSOptions selects how the panel obtains its certificate.
type TLSOptions struct {
	PublicURL string // https URL nodes and operators reach the panel at
	DBPath    string // ACME's cache lives next to it
	// SecretPath locates the self-signed key (panel-tls.key) next to the
	// sealing secret.
	SecretPath string
	ACMEEmail  string
	CertFile   string
	KeyFile    string
	Logger     *slog.Logger
}

const (
	selfSignedKeyFile  = "panel-tls.key"
	selfSignedValidity = 365 * 24 * time.Hour
)

// LoadTLS returns the panel's TLS config and, in self-signed mode only, the
// SPKI pin nodes must verify (empty otherwise). The mode is ACME when an
// email is set and the public URL names a domain, else the cert files when
// given, else a self-signed certificate.
func LoadTLS(o TLSOptions) (*tls.Config, string, error) {
	if (o.CertFile == "") != (o.KeyFile == "") {
		return nil, "", errors.New("--tls-cert and --tls-key must be given together")
	}
	host, err := publicHost(o.PublicURL)
	if err != nil {
		return nil, "", err
	}
	isIP := net.ParseIP(host) != nil

	switch {
	case o.ACMEEmail != "" && !isIP:
		mgr, err := acme.NewManager(acme.Config{
			CacheDir: filepath.Join(filepath.Dir(o.DBPath), "acme"),
			Email:    o.ACMEEmail,
			Domains:  []string{host},
			Logger:   o.Logger,
		})
		if err != nil {
			return nil, "", err
		}
		return mgr.TLSConfig(), "", nil
	case o.CertFile != "":
		cert, err := tls.LoadX509KeyPair(o.CertFile, o.KeyFile)
		if err != nil {
			return nil, "", fmt.Errorf("load tls cert: %w", err)
		}
		return &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}, "", nil
	default:
		return selfSignedTLS(filepath.Join(filepath.Dir(o.SecretPath), selfSignedKeyFile), host)
	}
}

// publicHost is the host of the https URL nodes reach the panel at. Join
// tokens carry that URL and nodes send their secrets to it, so any other
// scheme is refused.
func publicHost(publicURL string) (string, error) {
	u, err := url.Parse(publicURL)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("--public-url %q is not a valid URL", publicURL)
	}
	if u.Scheme != "https" {
		return "", fmt.Errorf("--public-url %q must start with https://: the panel serves nodes over TLS only", publicURL)
	}
	return u.Hostname(), nil
}

// selfSignedTLS builds a fresh certificate for host from the persisted key,
// so the pin (which covers only the key) survives restarts and renewals.
func selfSignedTLS(keyPath, host string) (*tls.Config, string, error) {
	key, err := loadOrCreateTLSKey(keyPath)
	if err != nil {
		return nil, "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, "", err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: host},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(selfSignedValidity),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	if ip := net.ParseIP(host); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{host}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, "", fmt.Errorf("create self-signed cert: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, "", err
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}},
		MinVersion:   tls.VersionTLS12,
	}
	sum := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	return cfg, hex.EncodeToString(sum[:]), nil
}

// loadOrCreateTLSKey reads the ECDSA P-256 key at path (PEM), creating it
// with mode 0600 when the file does not exist.
func loadOrCreateTLSKey(path string) (*ecdsa.PrivateKey, error) {
	raw, err := readKeyFile(path)
	switch {
	case err == nil:
		block, _ := pem.Decode(raw)
		if block == nil {
			return nil, fmt.Errorf("%s: not a PEM file", path)
		}
		key, err := x509.ParseECPrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return key, nil
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	out := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
	if err := os.WriteFile(path, out, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}
