// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package sharelink_test

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

func TestRoundTrip(t *testing.T) {
	t.Parallel()
	want := &config.ClientConfig{
		Servers: []config.ClientServer{
			{Type: config.TransportReality, Addr: "vps.example.com:443", SNI: "www.cloudflare.com"},
			{Type: config.TransportQUIC, Addr: "vps.example.com:18443"},
		},
		ServerStaticKeyB64: "AAAA",
		StaticKeyPath:      "client.key",
		SOCKS5Listen:       "127.0.0.1:1080",
	}
	link, err := sharelink.Encode(want)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if !strings.HasPrefix(link, sharelink.Scheme) {
		t.Fatalf("missing scheme: %q", link)
	}

	got, err := sharelink.Decode(link)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ServerStaticKeyB64 != want.ServerStaticKeyB64 {
		t.Errorf("ServerStaticKeyB64 mismatch")
	}
	if len(got.Servers) != 2 {
		t.Fatalf("servers len: %d", len(got.Servers))
	}
	if got.Servers[0].Type != config.TransportReality ||
		got.Servers[0].SNI != "www.cloudflare.com" {
		t.Errorf("server[0] mismatch: %+v", got.Servers[0])
	}
	if got.Servers[1].Type != config.TransportQUIC {
		t.Errorf("server[1] mismatch: %+v", got.Servers[1])
	}
}

// TestLinkNeverCarriesRouting: direct routing is the user's own
// choice, so a link neither exports it nor imposes one.
func TestLinkNeverCarriesRouting(t *testing.T) {
	t.Parallel()
	cfg := &config.ClientConfig{
		Servers:            []config.ClientServer{{Type: config.TransportQUIC, Addr: "vps.example.com:443"}},
		ServerStaticKeyB64: "AAAA",
		Routing:            config.DirectRules{DirectDomains: []string{"preset:ru"}, DirectCIDRs: []string{"10.0.0.0/8"}},
	}
	link, err := sharelink.Encode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(decodeBody(t, link), "preset:ru") {
		t.Fatal("encoded link carries the routing block")
	}
	if len(cfg.Routing.DirectDomains) != 1 {
		t.Fatal("Encode modified the caller's config")
	}

	forged := sharelink.Scheme + base64.RawURLEncoding.EncodeToString(
		[]byte(`{"ServerStaticKeyB64":"AAAA","Routing":{"DirectDomains":["com"],"DirectCIDRs":["0.0.0.0/0"]}}`))
	got, err := sharelink.Decode(forged)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Routing.DirectDomains) != 0 || len(got.Routing.DirectCIDRs) != 0 {
		t.Fatalf("decoded link imposed routing: %+v", got.Routing)
	}
}

// TestLinkCarriesOnlyTheServer: the SOCKS listener, the key file and
// cover traffic are the client's own settings. A link that sets them is
// read without them, and Encode leaves them out.
func TestLinkCarriesOnlyTheServer(t *testing.T) {
	t.Parallel()
	const server = `"Servers":[{"Type":"quic","Addr":"vps.example.com:443"}],"ServerStaticKeyB64":"AAAA","StaticKeyInlineB64":"BBBB"`
	for name, tc := range map[string]struct {
		field, value string
		unset        func(*config.ClientConfig) bool
	}{
		"socks listener": {`"SOCKS5Listen":"0.0.0.0:1080"`, "0.0.0.0:1080", func(c *config.ClientConfig) bool { return c.SOCKS5Listen == "" }},
		"key file":       {`"StaticKeyPath":"/sdcard/veil.key"`, "/sdcard/veil.key", func(c *config.ClientConfig) bool { return c.StaticKeyPath == "" }},
		"decoy":          {`"Decoy":{"Enabled":true,"Concurrency":64}`, `"Concurrency":64`, func(c *config.ClientConfig) bool { return c.Decoy == (config.DecoyConfig{}) }},
		"mimicry":        {`"Mimicry":"video"`, "video", func(c *config.ClientConfig) bool { return c.Mimicry == "" }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			body := []byte("{" + server + "," + tc.field + "}")
			got, err := sharelink.Decode(sharelink.Scheme + base64.RawURLEncoding.EncodeToString(body))
			if err != nil {
				t.Fatal(err)
			}
			if !tc.unset(got) {
				t.Fatalf("decoded link set %s: %+v", tc.field, got)
			}
			if got.Servers[0].Addr != "vps.example.com:443" || got.ServerStaticKeyB64 != "AAAA" || got.StaticKeyInlineB64 != "BBBB" {
				t.Fatalf("decoded link lost the server: %+v", got)
			}

			var local config.ClientConfig
			if err := json.Unmarshal(body, &local); err != nil {
				t.Fatal(err)
			}
			link, err := sharelink.Encode(&local)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(decodeBody(t, link), tc.value) {
				t.Fatalf("encoded link carries %s", tc.field)
			}
		})
	}
}

func decodeBody(t *testing.T, link string) string {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(link, sharelink.Scheme))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestDecodeRejectsBadPrefix(t *testing.T) {
	t.Parallel()
	if _, err := sharelink.Decode("https://wrong"); err == nil {
		t.Fatal("expected error on bad prefix")
	}
}

func TestDecodeRejectsBadBase64(t *testing.T) {
	t.Parallel()
	if _, err := sharelink.Decode("veil://!!!notbase64!!!"); err == nil {
		t.Fatal("expected error on bad base64")
	}
}

// Admin panels before v0.2.1 issued veil://<transport>?addr=… links;
// their owner needs to hear that, not a base64 error.
func TestDecodeExplainsOldFormat(t *testing.T) {
	t.Parallel()
	_, err := sharelink.Decode("veil://reality?addr=203.0.113.7:443&sni=www.microsoft.com&pbk=abc")
	if err == nil || err.Error() != "this is an old-format link; ask for a new one" {
		t.Fatalf("err = %v", err)
	}
}

func TestEncodeRejectsNil(t *testing.T) {
	t.Parallel()
	if _, err := sharelink.Encode(nil); err == nil {
		t.Fatal("expected error on nil config")
	}
}

func TestLinkRoundTripsNodes(t *testing.T) {
	t.Parallel()
	want := &config.ClientConfig{
		Nodes: []config.ClientNode{
			{ID: "n1", Name: "de-1", Group: "Germany", ServerStaticKeyB64: "a2V5",
				Servers: []config.ClientServer{{Type: config.TransportReality, Addr: "de1.example:443", SNI: "example.com"}}},
			{ID: "n2", Name: "nl-1", Group: "Netherlands", ServerStaticKeyB64: "a2V5Mg==",
				Servers: []config.ClientServer{{Type: config.TransportQUIC, Addr: "nl1.example:18443"}}},
		},
		StaticKeyInlineB64: "Y2xpZW50",
	}
	link, err := sharelink.Encode(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := sharelink.Decode(link)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Nodes, want.Nodes) {
		t.Fatalf("nodes = %+v, want %+v", got.Nodes, want.Nodes)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("decoded link does not validate: %v", err)
	}
}

// The v0.5 link, from before nodes, still decodes into a single node.
func TestOldLinkStillDecodes(t *testing.T) {
	t.Parallel()
	const old = "veil://eyJTZXJ2ZXJzIjpbeyJUeXBlIjoicmVhbGl0eSIsIkFkZHIiOiIyMDMuMC4xMTMuNzo0NDMifV0sIlNlcnZlclN0YXRpY0tleUI2NCI6ImMyVnlkbVZ5IiwiU3RhdGljS2V5SW5saW5lQjY0IjoiWTJ4cFpXNTAifQ"
	got, err := sharelink.Decode(old)
	if err != nil {
		t.Fatal(err)
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
	nodes := got.NodeList()
	if len(nodes) != 1 || nodes[0].Servers[0].Addr != "203.0.113.7:443" || nodes[0].ServerStaticKeyB64 != "c2VydmVy" {
		t.Fatalf("NodeList() = %+v", nodes)
	}
}
