// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package admin

import (
	"encoding/base64"
	"testing"

	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

// The admin UI used to build links in a format no client could parse
// and without the user's private key.
func TestUserLinkDecodes(t *testing.T) {
	srv, _ := crypto.GenerateKeypair()
	cli, _ := crypto.GenerateKeypair()
	s := &Server{serverInfo: &ServerInfo{
		StaticPubkeyB64: base64.StdEncoding.EncodeToString(srv.Public),
		Transports: []TransportInfo{
			{Type: "reality", Addr: "vpn.example.net:443", SNI: "www.example.com"},
			{Type: "quic", Addr: "vpn.example.net:443"},
		},
	}}
	link := s.userLink(base64.StdEncoding.EncodeToString(cli.Private))
	cfg, err := sharelink.Decode(link)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("link does not validate: %v", err)
	}
	if len(cfg.Servers) != 2 || cfg.StaticKeyInlineB64 == "" || cfg.Servers[0].Fingerprint != "rotate" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if (&Server{}).userLink("x") != "" {
		t.Fatal("link built without server info")
	}
	wildcard := &Server{serverInfo: &ServerInfo{
		StaticPubkeyB64: s.serverInfo.StaticPubkeyB64,
		Transports: []TransportInfo{
			{Type: "reality", Addr: "0.0.0.0:443"},
			{Type: "quic", Addr: ":18443"},
			{Type: "quic", Addr: "[::]:18443"},
		},
	}}
	if wildcard.userLink("x") != "" {
		t.Fatal("link built from wildcard listen addresses")
	}
}
