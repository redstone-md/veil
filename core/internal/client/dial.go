// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/dpi/utlsdial"
	"github.com/redstone-md/veil/core/internal/transport"
	"github.com/redstone-md/veil/core/internal/transport/masquetr"
	"github.com/redstone-md/veil/core/internal/transport/quictr"
	"github.com/redstone-md/veil/core/internal/transport/realitytr"
	"github.com/redstone-md/veil/core/internal/transport/wsstr"
)

// LoadStaticKey returns the client's Noise static keypair from the
// inline key or the key file (created on first use).
func LoadStaticKey(cfg *config.ClientConfig) (*crypto.Keypair, error) {
	if cfg.StaticKeyInlineB64 != "" {
		priv, err := base64.StdEncoding.DecodeString(cfg.StaticKeyInlineB64)
		if err != nil {
			return nil, fmt.Errorf("decode inline static key: %w", err)
		}
		return crypto.KeypairFromPrivate(priv)
	}
	return crypto.LoadOrCreateKeypair(cfg.StaticKeyPath)
}

// BuildFallback assembles the staggered multi-transport dialer for one
// node's endpoints, tried in list order. serverPub is that node's key.
// Shared by the client and by bridge upstreams.
func BuildFallback(servers []config.ClientServer, serverPub []byte, logger *slog.Logger) (*transport.FallbackDialer, error) {
	fb := transport.NewFallback(logger)
	for i, s := range servers {
		d, err := buildDialer(s, serverPub)
		if err != nil {
			return nil, fmt.Errorf("servers[%d]: %w", i, err)
		}
		fb.Add(string(s.Type), s.Addr, d)
	}
	return fb, nil
}

func buildDialer(s config.ClientServer, serverStaticPub []byte) (transport.Dialer, error) {
	switch s.Type {
	case config.TransportQUIC:
		return quictr.NewDialer(), nil
	case config.TransportWSS:
		dc := wsstr.DialConfig{
			SNI:                s.SNI,
			Path:               s.Path,
			InsecureSkipVerify: s.InsecureSkipVerify(),
		}
		if s.Fingerprint != "off" {
			fp := utlsdial.FingerprintChromeAuto
			if s.Fingerprint != "" {
				fp = utlsdial.Fingerprint(s.Fingerprint)
			}
			hello, err := utlsdial.HelloID(fp)
			if err != nil {
				return nil, err
			}
			dc.UserAgent = utlsdial.UserAgent(hello)
			insecure := s.InsecureSkipVerify()
			dc.TLSDial = func(ctx context.Context, network, addr, sni string) (net.Conn, error) {
				return utlsdial.Dial(ctx, network, addr, utlsdial.Options{
					Fingerprint:        fp,
					SNI:                sni,
					InsecureSkipVerify: insecure,
					NextProtos:         []string{"http/1.1"},
				})
			}
		}
		return wsstr.NewDialer(dc), nil
	case config.TransportReality:
		secret, err := realitytr.DeriveAuthSecret(serverStaticPub)
		if err != nil {
			return nil, err
		}
		fp := utlsdial.Fingerprint(s.Fingerprint)
		switch fp {
		case "off":
			fp = ""
		case utlsdial.FingerprintRandomized, "randomized":
			return nil, fmt.Errorf("reality: fingerprint %q is not supported — randomised ClientHellos often "+
				"lack TLS 1.3, which Reality requires; use \"rotate\" (random realistic browser per connection) "+
				"or chrome / firefox / safari / edge / ios", s.Fingerprint)
		case "rotate":
			return realitytr.NewDialer(realitytr.DialConfig{Secret: secret, SNI: s.SNI, Rotate: true}), nil
		}
		hello, err := utlsdial.HelloID(fp)
		if err != nil {
			return nil, err
		}
		return realitytr.NewDialer(realitytr.DialConfig{
			Secret:      secret,
			SNI:         s.SNI,
			Fingerprint: hello,
		}), nil
	case config.TransportMASQUE:
		return masquetr.NewDialer(masquetr.DialConfig{
			ProxyAddr:          s.Addr,
			Path:               s.Path,
			SNI:                s.SNI,
			InsecureSkipVerify: s.InsecureSkipVerify(),
		}), nil
	default:
		return nil, fmt.Errorf("unknown transport type %q", s.Type)
	}
}
