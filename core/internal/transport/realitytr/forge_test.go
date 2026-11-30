// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package realitytr

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

var testSecret = []byte("0123456789abcdef0123456789abcdef")

func TestForgedCertMatchesProfile(t *testing.T) {
	for _, p := range []certProfile{
		{keyAlg: x509.RSA, rsaBits: 2048, chainDER: 4700, certs: 3},
		{keyAlg: x509.ECDSA, chainDER: 2300, certs: 2},
		{keyAlg: x509.RSA, rsaBits: 2048, chainDER: 900, certs: 1},
	} {
		cert, err := forgeCertificate("example.com", &p, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		der := cert.Certificate[0]
		want := p.chainDER + 5*(p.certs-1)
		if d := len(der) - want; d < -16 || d > 64 {
			t.Errorf("%v/%d: forged DER %d bytes, want ≈%d", p.keyAlg, p.chainDER, len(der), want)
		}
		leaf, _ := x509.ParseCertificate(der)
		if leaf.PublicKeyAlgorithm != p.keyAlg {
			t.Errorf("key alg %v, want %v", leaf.PublicKeyAlgorithm, p.keyAlg)
		}
		if !verifyBinding(testSecret, cert.Certificate) {
			t.Error("client rejects our own forged certificate")
		}
		if verifyBinding([]byte("another-deployment-secret-000000"), cert.Certificate) {
			t.Error("binding accepted under a different secret")
		}
	}
}

func TestProbeTargetAndSpoofDetection(t *testing.T) {
	var gets atomic.Int32
	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		_, _ = io.WriteString(w, "<html>real site</html>")
	}))
	target.EnableHTTP2 = true
	target.StartTLS()
	defer target.Close()
	addr := target.Listener.Addr().String()

	p, err := probeTarget(context.Background(), addr, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	if p.chainDER == 0 || !p.h2 {
		t.Fatalf("probe: %+v", p)
	}

	// Simulate TSPU relaying our Reality ClientHello to the real site:
	// dial the real site directly. The client must notice the foreign
	// certificate, browse like a browser, and fail with ErrSpoofed.
	_, err = Dial(context.Background(), addr, DialConfig{Secret: testSecret, SNI: "example.com"})
	if !errors.Is(err, ErrSpoofed) {
		t.Fatalf("dial real site: err = %v, want ErrSpoofed", err)
	}
	if gets.Load() != 1 {
		t.Fatalf("decoy page fetches = %d, want 1", gets.Load())
	}
}

// TestRealityEndToEnd: authenticated clients get the forged (bound)
// certificate shaped like the target; probes get the real site.
func TestRealityEndToEnd(t *testing.T) {
	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "real site")
	}))
	target.EnableHTTP2 = true
	target.StartTLS()
	defer target.Close()

	ln, err := Listen(ListenConfig{
		Addr: "127.0.0.1:0", Secret: testSecret,
		TargetSNI: "example.com", TargetAddr: target.Listener.Addr().String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	srvAddr := ln.tcpLn.Addr().String()

	go func() {
		for {
			c, err := ln.Accept(context.Background())
			if err != nil {
				return
			}
			go func(c net.Conn) { _, _ = io.Copy(c, c) }(c.(net.Conn))
		}
	}()

	time.Sleep(300 * time.Millisecond) // let the target probe land
	c, err := Dial(context.Background(), srvAddr, DialConfig{Secret: testSecret, SNI: "example.com"})
	if err != nil {
		t.Fatalf("authenticated dial: %v", err)
	}
	defer c.Close()
	if alpn := c.(*realityClientConn).ConnectionState().NegotiatedProtocol; alpn != "h2" {
		t.Errorf("ALPN %q, want h2 like the target", alpn)
	}
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo: %q %v", buf, err)
	}

	// An unauthenticated probe is spliced to the real site.
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: target.Client().Transport.(*http.Transport).TLSClientConfig.Clone()}}
	client.Transport.(*http.Transport).TLSClientConfig.InsecureSkipVerify = true
	client.Transport.(*http.Transport).TLSClientConfig.ServerName = "example.com"
	resp, err := client.Get("https://" + srvAddr + "/")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "real site" {
		t.Fatalf("probe saw %q, want the real site", body)
	}
}

// TestLegacyServerCertOptIn: servers from before certificate binding
// used a serial-1 self-signed ECDSA certificate. Anyone can make one,
// so clients accept it only with VEIL_REALITY_LEGACY_SERVER=1.
func TestLegacyServerCertOptIn(t *testing.T) {
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"example.com"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	if verifyBinding(testSecret, [][]byte{der}) {
		t.Fatal("serial-1 certificate accepted without opt-in")
	}
	acceptLegacyServerCert = true
	defer func() { acceptLegacyServerCert = false }()
	if !verifyBinding(testSecret, [][]byte{der}) {
		t.Fatal("legacy self-signed serial-1 certificate rejected with opt-in")
	}
	tpl.SerialNumber = big.NewInt(424242) // a CA-ish serial: not ours
	der2, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &priv.PublicKey, priv)
	if verifyBinding(testSecret, [][]byte{der2}) {
		t.Fatal("foreign certificate accepted")
	}
}

// TestBoundAuthAllPresets: every rotate preset produces a ClientHello
// whose v2 (hello-bound) tag the server accepts with v1 disabled.
func TestBoundAuthAllPresets(t *testing.T) {
	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	target.EnableHTTP2 = true
	target.StartTLS()
	defer target.Close()
	ln, err := Listen(ListenConfig{
		Addr: "127.0.0.1:0", Secret: testSecret, RequireBoundAuth: true,
		TargetSNI: "example.com", TargetAddr: target.Listener.Addr().String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept(context.Background())
			if err != nil {
				return
			}
			go func(c net.Conn) { _, _ = io.Copy(c, c) }(c.(net.Conn))
		}
	}()
	for _, preset := range rotatePresets {
		c, err := Dial(context.Background(), ln.tcpLn.Addr().String(),
			DialConfig{Secret: testSecret, SNI: "example.com", Fingerprint: preset})
		if err != nil {
			t.Fatalf("%s: %v", preset.Str(), err)
		}
		_, _ = c.Write([]byte("x"))
		b := make([]byte, 1)
		if _, err := io.ReadFull(c, b); err != nil {
			t.Fatalf("%s: echo: %v", preset.Str(), err)
		}
		_ = c.Close()
	}
}

// TestBoundTagNotTransplantable: a SessionID lifted from one
// ClientHello does not verify in another (the 2026-11 review's
// hello-hijack probe).
func TestBoundTagNotTransplantable(t *testing.T) {
	ha, hb := [32]byte{1}, [32]byte{2}
	id, err := BuildBoundSessionID(testSecret, ha)
	if err != nil {
		t.Fatal(err)
	}
	v := NewVerifier(testSecret)
	if _, err := v.VerifyHello(id, &hb); !errors.Is(err, ErrAuthBadTag) {
		t.Fatalf("transplanted tag: %v", err)
	}
	if _, err := v.VerifyHello(id, &ha); err != nil {
		t.Fatalf("genuine tag: %v", err)
	}
	v1 := NewVerifier(testSecret)
	v1.AllowV1 = false
	old, _ := BuildAuthSessionID(testSecret)
	if _, err := v1.VerifyHello(old, &ha); !errors.Is(err, ErrAuthUnbound) {
		t.Fatalf("v1 tag with v1 disabled: %v", err)
	}
}
