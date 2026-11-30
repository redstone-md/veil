// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package realitytr

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	mrand "math/rand/v2"
	"net"
	"os"
	"sync/atomic"
	"time"
)

// certProfile describes what the real target serves, so the
// certificate shown to authenticated clients has the same shape on the
// wire. In TLS 1.3 the Certificate and CertificateVerify messages are
// encrypted, but their *lengths* are not: a passive observer who knows
// that SNI X always answers with a ~4.5 KB RSA chain can trivially
// flag a server that answers X with a 0.5 KB ECDSA certificate.
type certProfile struct {
	keyAlg   x509.PublicKeyAlgorithm
	rsaBits  int
	curve    elliptic.Curve
	chainDER int  // total DER bytes of the served chain
	certs    int  // number of certificates in the chain
	h2       bool // target negotiated ALPN h2
}

// defaultProfile approximates a typical Let's Encrypt / public-CA
// RSA-2048 chain (leaf + intermediate) — what most HTTPS sites serve.
var defaultProfile = certProfile{keyAlg: x509.RSA, rsaBits: 2048, chainDER: 2600, certs: 2, h2: true}

// probeTarget performs one TLS handshake with the real target and
// records the shape of its certificate chain.
func probeTarget(ctx context.Context, addr, sni string) (*certProfile, error) {
	d := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 8 * time.Second},
		Config: &tls.Config{
			ServerName:         sni,
			NextProtos:         []string{"h2", "http/1.1"},
			InsecureSkipVerify: true, // measuring only
			MinVersion:         tls.VersionTLS12,
		},
	}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	st := c.(*tls.Conn).ConnectionState()
	if len(st.PeerCertificates) == 0 {
		return nil, errors.New("realitytr: target presented no certificate")
	}
	p := &certProfile{certs: len(st.PeerCertificates), h2: st.NegotiatedProtocol == "h2"}
	for _, crt := range st.PeerCertificates {
		p.chainDER += len(crt.Raw)
	}
	leaf := st.PeerCertificates[0]
	p.keyAlg = leaf.PublicKeyAlgorithm
	switch k := leaf.PublicKey.(type) {
	case *rsa.PublicKey:
		p.rsaBits = k.N.BitLen()
	case *ecdsa.PublicKey:
		p.curve = k.Curve
	case ed25519.PublicKey:
	default:
		p.keyAlg, p.rsaBits = x509.RSA, 2048
	}
	return p, nil
}

func (p *certProfile) newKey() (crypto.Signer, error) {
	switch p.keyAlg {
	case x509.ECDSA:
		curve := p.curve
		if curve == nil {
			curve = elliptic.P256()
		}
		return ecdsa.GenerateKey(curve, rand.Reader)
	case x509.Ed25519:
		_, k, err := ed25519.GenerateKey(rand.Reader)
		return k, err
	default:
		bits := p.rsaBits
		if bits < 2048 || bits > 4096 {
			bits = 2048
		}
		return rsa.GenerateKey(rand.Reader, bits)
	}
}

// certBindingSerial derives the forged certificate's serial number
// from the deployment secret and the certificate's public key. The
// client recomputes it to tell its own server apart from a middlebox
// that relays the handshake to the real site (TSPU "active spoofing").
// A 127-bit positive serial is exactly what public CAs issue, so the
// field looks ordinary.
func certBindingSerial(secret, spki []byte) *big.Int {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("VEIL-REALITY-CERT-V1\x00"))
	m.Write(spki)
	sum := m.Sum(nil)[:16]
	sum[0] &= 0x7f
	sum[0] |= 0x40 // keep it 16 bytes long, like CA-issued serials
	return new(big.Int).SetBytes(sum)
}

// forgeCertificate builds a self-signed certificate for sni whose key
// type matches the profile and whose DER size is padded (with
// plausible extra SAN entries) to the target's whole chain size, so
// the encrypted Certificate message has the target's length.
func forgeCertificate(sni string, p *certProfile, secret []byte) (tls.Certificate, error) {
	key, err := p.newKey()
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("realitytr: generate key: %w", err)
	}
	spki, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		return tls.Certificate{}, err
	}
	// The real chain has (certs-1) extra 5-byte list entries; fold
	// them into the target size of our single certificate.
	want := p.chainDER + 5*(p.certs-1)
	names := []string{sni}
	if len(sni) > 0 && sni[0] != '*' {
		names = append(names, "*."+sni)
	}
	now := time.Now()
	build := func(dns []string) ([]byte, error) {
		tpl := &x509.Certificate{
			SerialNumber:          certBindingSerial(secret, spki),
			Subject:               pkix.Name{CommonName: sni},
			Issuer:                pkix.Name{CommonName: sni},
			NotBefore:             now.Add(-time.Duration(24+mrand.IntN(24*40)) * time.Hour),
			NotAfter:              now.Add(time.Duration(24*30+mrand.IntN(24*50)) * time.Hour),
			KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
			ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
			BasicConstraintsValid: true,
			DNSNames:              dns,
		}
		return x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key)
	}
	der, err := build(names)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("realitytr: x509 create: %w", err)
	}
	// Pad with sub-domain SANs until we reach the target size.
	for i := 0; len(der) < want && i < 400; i++ {
		short := want - len(der)
		label := subdomainLabels[i%len(subdomainLabels)]
		if i >= len(subdomainLabels) {
			label = fmt.Sprintf("%s%d", label, i/len(subdomainLabels))
		}
		name := label + "." + sni
		if over := len(name) + 4 - short; over > 0 && len(name)-over > len(sni)+2 {
			name = name[over:] // last entry: trim to land on the size
		}
		names = append(names, name)
		if der, err = build(names); err != nil {
			return tls.Certificate{}, fmt.Errorf("realitytr: x509 create: %w", err)
		}
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

var subdomainLabels = []string{
	"www", "m", "api", "cdn", "static", "img", "login", "account", "auth",
	"mail", "news", "shop", "support", "help", "docs", "dev", "beta",
	"media", "video", "assets", "s", "app", "id", "pay", "status",
}

// forgedCert holds the certificates served to authenticated clients,
// one per accepted auth secret (the certificate serial is bound to the
// secret the client authenticated with), swapped atomically when a
// target probe completes.
type forgedCert struct {
	secrets [][]byte
	certs   []atomic.Pointer[tls.Certificate]
}

func newForgedCert(sni string, secrets [][]byte) (*forgedCert, error) {
	f := &forgedCert{secrets: secrets, certs: make([]atomic.Pointer[tls.Certificate], len(secrets))}
	for i, sec := range secrets {
		c, err := forgeCertificate(sni, &defaultProfile, sec)
		if err != nil {
			return nil, err
		}
		f.certs[i].Store(&c)
	}
	return f, nil
}

// tlsConfig returns the server config for clients that authenticated
// with secret i: TLS 1.3 only (in 1.2 the certificate would travel in
// clear text) and ALPN h2 / http/1.1 like a real web server.
func (f *forgedCert) tlsConfig(i int) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return f.certs[i].Load(), nil
		},
		NextProtos: []string{"h2", "http/1.1"},
	}
}

// matchTarget probes the target and re-forges the certificates in its
// shape. Runs in the background so a slow or unreachable target never
// delays startup; until it finishes the default profile is served.
func (f *forgedCert) matchTarget(addr, sni string, logf func(msg string, args ...any)) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	p, err := probeTarget(ctx, addr, sni)
	if err != nil {
		logf("reality: target probe failed; serving a generic RSA-2048-sized certificate",
			"target", addr, "err", err)
		return
	}
	for i, sec := range f.secrets {
		cert, err := forgeCertificate(sni, p, sec)
		if err != nil {
			logf("reality: forge certificate failed", "err", err)
			return
		}
		f.certs[i].Store(&cert)
	}
	logf("reality: certificate matched to target",
		"target", addr, "key", p.keyAlg.String(), "chain_bytes", p.chainDER, "certs", p.certs)
}

// verifyBinding is the client-side check: does the leaf certificate
// carry the serial our server derives from the shared secret? A
// legacy server (pre-binding releases) used serial 1 on a self-signed
// certificate; that is accepted so old servers keep working, while a
// CA-issued certificate relayed by a middlebox is not.
// acceptLegacyServerCert: VEIL_REALITY_LEGACY_SERVER=1 lets this
// client talk to servers that predate certificate binding.
var acceptLegacyServerCert = os.Getenv("VEIL_REALITY_LEGACY_SERVER") == "1"

func verifyBinding(secret []byte, rawCerts [][]byte) (ours bool) {
	if len(rawCerts) == 0 {
		return false
	}
	leaf, err := x509.ParseCertificate(rawCerts[0])
	if err != nil {
		return false
	}
	if leaf.SerialNumber.Cmp(certBindingSerial(secret, leaf.RawSubjectPublicKeyInfo)) == 0 {
		return true
	}
	if !acceptLegacyServerCert {
		// A serial-1 self-signed certificate is trivial for an
		// interceptor to produce, so it is no longer accepted unless
		// explicitly enabled for a not-yet-upgraded server.
		return false
	}
	// Self-signature check done directly: CheckSignatureFrom would
	// demand that the "parent" be a CA, which the legacy cert is not.
	legacy := leaf.SerialNumber.Cmp(big.NewInt(1)) == 0 && len(rawCerts) == 1 &&
		leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) == nil
	return legacy
}
