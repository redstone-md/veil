// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"bytes"
	"net"
	"testing"

	"github.com/flynn/noise"

	"github.com/redstone-md/veil/core/internal/crypto"
)

type tconn struct{ net.Conn }

// legacyResponder is the pre-negotiation responder: empty msg2
// payload, msg3 payload ignored.
func legacyResponder(conn *tconn, kp crypto.Keypair) (*Established, error) {
	hs, err := crypto.NewHandshake(crypto.HandshakeConfig{Role: crypto.RoleResponder, LocalStatic: kp})
	if err != nil {
		return nil, err
	}
	in, err := readFramed(conn)
	if err != nil {
		return nil, err
	}
	if _, _, _, err := hs.ReadMessage(nil, in); err != nil {
		return nil, err
	}
	msg, _, _, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return nil, err
	}
	if err := writeFramed(conn, msg); err != nil {
		return nil, err
	}
	if in, err = readFramed(conn); err != nil {
		return nil, err
	}
	_, recv, send, err := hs.ReadMessage(nil, in)
	if err != nil {
		return nil, err
	}
	return &Established{Send: send, Recv: recv}, nil
}

// legacyInitiator ignores the msg2 offer and sends an empty msg3.
func legacyInitiator(conn *tconn, kp crypto.Keypair, remote []byte) (*Established, error) {
	hs, err := crypto.NewHandshake(crypto.HandshakeConfig{Role: crypto.RoleInitiator, LocalStatic: kp, RemoteStatic: remote})
	if err != nil {
		return nil, err
	}
	msg, _, _, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return nil, err
	}
	if err := writeFramed(conn, msg); err != nil {
		return nil, err
	}
	in, err := readFramed(conn)
	if err != nil {
		return nil, err
	}
	if _, _, _, err := hs.ReadMessage(nil, in); err != nil {
		return nil, err
	}
	msg, send, recv, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return nil, err
	}
	if err := writeFramed(conn, msg); err != nil {
		return nil, err
	}
	return &Established{Send: send, Recv: recv}, nil
}

type hsFn func(c *tconn) (*Established, error)

func runPair(t *testing.T, cli, srv hsFn) (*SecureChannel, *SecureChannel) {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	type res struct {
		est *Established
		err error
	}
	cc, sc := make(chan res, 1), make(chan res, 1)
	go func() { e, err := cli(&tconn{a}); cc <- res{e, err} }()
	go func() { e, err := srv(&tconn{b}); sc <- res{e, err} }()
	c, s := <-cc, <-sc
	if c.err != nil || s.err != nil {
		t.Fatalf("handshake: cli=%v srv=%v", c.err, s.err)
	}
	if c.est.Cipher != s.est.Cipher {
		t.Fatalf("cipher mismatch: cli=%s srv=%s", c.est.Cipher, s.est.Cipher)
	}
	if c.est.Rekey != s.est.Rekey {
		t.Fatalf("rekey mismatch: cli=%v srv=%v", c.est.Rekey, s.est.Rekey)
	}
	return NewSecureChannel(&tconn{a}, c.est), NewSecureChannel(&tconn{b}, s.est)
}

func roundTrip(t *testing.T, a, b *SecureChannel) {
	t.Helper()
	for i, msg := range [][]byte{[]byte("hello"), bytes.Repeat([]byte{0xAB}, 14*1024), {1}} {
		errc := make(chan error, 1)
		go func() { errc <- a.SendFrame(msg) }()
		got, err := b.RecvFrame()
		if err != nil {
			t.Fatalf("msg %d recv: %v", i, err)
		}
		if err := <-errc; err != nil {
			t.Fatalf("msg %d send: %v", i, err)
		}
		if !bytes.Equal(got, msg) {
			t.Fatalf("msg %d mismatch", i)
		}
	}
}

func TestCipherNegotiation(t *testing.T) {
	srvKP, _ := crypto.GenerateKeypair()
	cliKP, _ := crypto.GenerateKeypair()
	newCli := func(c *tconn) (*Established, error) { return HandshakeAsInitiator(c, *cliKP, srvKP.Public) }
	newSrv := func(c *tconn) (*Established, error) { return HandshakeAsResponder(c, *srvKP) }
	oldCli := func(c *tconn) (*Established, error) { return legacyInitiator(c, *cliKP, srvKP.Public) }
	oldSrv := func(c *tconn) (*Established, error) { return legacyResponder(c, *srvKP) }

	cases := []struct {
		name   string
		env    string
		cli    hsFn
		srv    hsFn
		expect crypto.TransportCipher
	}{
		{"both-aes", "aes", newCli, newSrv, crypto.CipherAES256GCM},
		{"no-hw-aes", "chacha", newCli, newSrv, crypto.CipherChaChaPoly},
		{"legacy-server", "aes", newCli, oldSrv, crypto.CipherChaChaPoly},
		{"legacy-client", "aes", oldCli, newSrv, crypto.CipherChaChaPoly},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("VEIL_CIPHER", tc.env)
			a, b := runPair(t, tc.cli, tc.srv)
			if a.Cipher() != tc.expect {
				t.Fatalf("got %s, want %s", a.Cipher(), tc.expect)
			}
			if wantRekey := tc.name == "both-aes" || tc.name == "no-hw-aes"; a.rekey != wantRekey || b.rekey != wantRekey {
				t.Fatalf("rekey negotiated cli=%v srv=%v, want %v", a.rekey, b.rekey, wantRekey)
			}
			roundTrip(t, a, b)
			roundTrip(t, b, a)
		})
	}
}

// TestChaChaWireCompat pins the transport-phase ChaCha record format
// to what flynn/noise's CipherState produces, i.e. what every earlier
// release speaks.
func TestChaChaWireCompat(t *testing.T) {
	var key [32]byte
	key[0] = 7
	ref := noise.CipherChaChaPoly.Cipher(key)
	ours := newAEADState(key, 0, crypto.CipherChaChaPoly)
	for n := uint64(0); n < 3; n++ {
		want := ref.Encrypt(nil, n, nil, []byte("payload"))
		got, err := ours.Encrypt(nil, nil, []byte("payload"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("nonce %d: ciphertext differs from flynn/noise", n)
		}
	}
}
