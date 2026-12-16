// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package serve wires the `veil serve` subcommand: load server
// configuration, bring up every configured transport listener,
// run the Noise XK responder handshake on each accepted connection,
// then drive a multiplexed VWP/1 session that forwards every
// accepted stream to its requested upstream target.
package serve

import (
	"context"
	"fmt"
	"log/slog"

	clipanel "github.com/redstone-md/veil/core/internal/cli/panel"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/transport"
	"github.com/redstone-md/veil/core/internal/users"
)

// run serves cfgPath's server; embedded, when set, is a panel to run in this
// process for the node to join.
func run(ctx context.Context, cfgPath, joinToken string, embedded *clipanel.Config) (err error) {
	ctx, fail := context.WithCancelCause(ctx)
	defer func() {
		// A failed panel cancels ctx: report its error, not what the
		// cancellation made of the step that was running.
		if cause := stopCause(ctx); cause != nil {
			err = cause
		}
		fail(nil)
	}()
	cfg, err := config.LoadServer(cfgPath)
	if err != nil {
		return err
	}
	if err := checkPanelConfig(cfg, joinToken); err != nil {
		return err
	}
	var local *localPanel
	if embedded != nil {
		if local, err = startLocalPanel(ctx, fail, cfg, *embedded, joinToken); err != nil {
			return err
		}
		defer local.Close()
	}
	deny, denyPolicy, err := buildDeny(cfg)
	if err != nil {
		return fmt.Errorf("deny_domains/deny_cidrs: %w", err)
	}

	staticKP, err := crypto.LoadOrCreateKeypair(cfg.StaticKeyPath)
	if err != nil {
		return err
	}
	slog.Info("server static key ready",
		"path", cfg.StaticKeyPath,
		"public_key_b64", crypto.EncodePublicKey(staticKP.Public),
	)

	authn, store, err := buildAuthenticator(cfg)
	if err != nil {
		return err
	}
	if store != nil {
		defer store.Close()
	}
	link, err := linkPanel(ctx, cfg, store, joinToken, local)
	if err != nil {
		return err
	}

	acmeMgr, err := buildACME(cfg)
	if err != nil {
		return err
	}

	sessions := users.NewSessions()
	srv := &server{
		staticKP:      *staticKP,
		authn:         authn,
		store:         store,
		sessions:      sessions,
		devices:       users.NewDevices(sessions),
		directory:     &nodesync.Directory{},
		acceptTunnels: cfg.TunnelsAccepted(),
		allowPrivate:  cfg.AllowPrivateTargets,
		deny:          deny,
		denyPolicy:    denyPolicy,
	}
	if err := startPanelAgent(ctx, cfg, srv, staticKP.Public, link); err != nil {
		return err
	}
	var br *bridge
	if len(cfg.Upstreams) > 0 {
		if br, err = buildBridge(cfg, staticKP.Public); err != nil {
			return err
		}
		srv.upstream = br.group
		srv.direct = br.rules
		go br.group.Run(ctx)
	}

	fanIn := transport.NewFanIn(slog.Default())
	for i, t := range cfg.Transports {
		addrs := t.Listens
		if len(addrs) == 0 {
			addrs = []string{t.Listen}
		}
		for _, addr := range addrs {
			leaf := t
			leaf.Listen = addr
			leaf.Listens = nil
			var extra [][]byte
			if t.Tunnel && t.Type == config.TransportReality {
				extra = br.realitySecrets
			}
			ln, err := buildListener(leaf, staticKP.Public, extra, acmeMgr)
			if err != nil {
				return fmt.Errorf("transport[%d] %s @ %s: %w", i, t.Type, addr, err)
			}
			if t.Tunnel {
				ln = br.tunnelListener(ln, t.Type == config.TransportReality)
			}
			label := fmt.Sprintf("%s@%s", t.Type, addr)
			fanIn.Add(label, ln)
			slog.Info("listening", append([]any{"transport", t.Type, "addr", addr}, congestionAttrs(t.Type)...)...)
		}
	}
	defer fanIn.Close()

	go func() {
		<-ctx.Done()
		_ = fanIn.Close()
	}()

	for {
		conn, err := fanIn.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			slog.Error("accept failed", "err", err)
			return err
		}
		go srv.serveConn(ctx, conn)
	}
}
