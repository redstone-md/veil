// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"net"
	"reflect"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/crypto"
)

// handshakeBoth runs cli and srv over a pipe and returns both results.
func handshakeBoth(t *testing.T, cli, srv hsFn) (c, s *Established) {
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
	cr, sr := <-cc, <-sc
	if cr.err != nil || sr.err != nil {
		t.Fatalf("handshake: cli=%v srv=%v", cr.err, sr.err)
	}
	return cr.est, sr.est
}

func TestDenyPolicyReachesInitiator(t *testing.T) {
	srvKP, _ := crypto.GenerateKeypair()
	cliKP, _ := crypto.GenerateKeypair()
	newCli := func(c *tconn) (*Established, error) { return HandshakeAsInitiator(c, *cliKP, srvKP.Public) }
	oldCli := func(c *tconn) (*Established, error) { return legacyInitiator(c, *cliKP, srvKP.Public) }
	withPolicy := func(p DenyPolicy) hsFn {
		return func(c *tconn) (*Established, error) {
			return HandshakeAsResponderWith(c, *srvKP, ResponderOptions{Deny: p})
		}
	}
	oldSrv := func(c *tconn) (*Established, error) { return legacyResponder(c, *srvKP) }
	ru := DenyPolicy{Domains: []string{"preset:ru", "test.ru"}, CIDRs: []string{"preset:ru", "10.0.0.0/8", "::1"}}

	for _, tc := range []struct {
		name string
		cli  hsFn
		srv  hsFn
		want DenyPolicy
	}{
		{"domains-and-networks", newCli, withPolicy(ru), ru},
		{"domains-only", newCli, withPolicy(DenyPolicy{Domains: []string{"test.ru"}}), DenyPolicy{Domains: []string{"test.ru"}}},
		{"networks-only", newCli, withPolicy(DenyPolicy{CIDRs: []string{"127.0.0.1"}}), DenyPolicy{CIDRs: []string{"127.0.0.1"}}},
		{"no-policy", newCli, withPolicy(DenyPolicy{}), DenyPolicy{}},
		{"legacy-server", newCli, oldSrv, DenyPolicy{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 20 { // padding length varies per handshake
				c, _ := handshakeBoth(t, tc.cli, tc.srv)
				if !reflect.DeepEqual(c.DenyPolicy, tc.want) {
					t.Fatalf("initiator got %+v, want %+v", c.DenyPolicy, tc.want)
				}
			}
		})
	}

	t.Run("legacy-client", func(t *testing.T) {
		a, b := runPair(t, oldCli, withPolicy(ru))
		roundTrip(t, a, b)
		roundTrip(t, b, a)
	})
}

// payloadResponder is a responder whose msg2 payload is exactly payload.
func payloadResponder(conn *tconn, kp crypto.Keypair, payload []byte) (*Established, error) {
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
	msg, _, _, err := hs.WriteMessage(nil, payload)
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

// initiatorPolicy is the policy an initiator reads from a msg2 payload.
func initiatorPolicy(t *testing.T, payload []byte) DenyPolicy {
	t.Helper()
	srvKP, _ := crypto.GenerateKeypair()
	cliKP, _ := crypto.GenerateKeypair()
	c, _ := handshakeBoth(t,
		func(c *tconn) (*Established, error) { return HandshakeAsInitiator(c, *cliKP, srvKP.Public) },
		func(c *tconn) (*Established, error) { return payloadResponder(c, *srvKP, payload) })
	return c.DenyPolicy
}

// TestDenyPolicyNeedsItsFlag: bytes after the flags are a policy only
// when the flag says so, and a broken section is no policy rather
// than a failed handshake.
func TestDenyPolicyNeedsItsFlag(t *testing.T) {
	section := []byte("\x00\x09test.ru\n\n")
	for _, tc := range []struct {
		name    string
		payload []byte
	}{
		{"flag-clear", append([]byte{capsVersion, capAESGCM}, section...)},
		{"overrun", []byte("\x01\x02\x00\xfftest.ru\n\n")},
		{"no-separator", []byte("\x01\x02\x00\x07test.ru")},
		{"truncated-length", []byte("\x01\x02\x00")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := initiatorPolicy(t, tc.payload); !got.Empty() {
				t.Fatalf("initiator read policy %+v from %q", got, tc.payload)
			}
		})
	}
}

// TestDenyPolicySizeBudget: the largest policy Check accepts still fits
// msg2 with the widest padding; one byte more is refused up front.
func TestDenyPolicySizeBudget(t *testing.T) {
	entry := strings.Repeat("a", MaxDenyPolicySize-len("\n\n"))
	largest := DenyPolicy{Domains: []string{entry}}
	if err := largest.Check(); err != nil {
		t.Fatalf("largest policy: %v", err)
	}
	payload := withPadding(encodeOffer(capAESGCM, largest), padMsg2Max, padMsg2Max)
	if got := initiatorPolicy(t, payload); !reflect.DeepEqual(got, largest) {
		t.Fatalf("largest policy arrived as %d domains", len(got.Domains))
	}

	tooLarge := DenyPolicy{Domains: []string{entry + "a"}}
	if err := tooLarge.Check(); err == nil || !strings.Contains(err.Error(), "preset:") {
		t.Fatalf("Check of an oversized policy = %v, want an error suggesting presets", err)
	}
	if err := (DenyPolicy{CIDRs: []string{"10.0.0.0/8\n::1"}}).Check(); err == nil {
		t.Fatal("Check accepted an entry spanning lines")
	}
}
