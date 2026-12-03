// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"log/slog"
	"strings"

	"github.com/redstone-md/veil/core/internal/route"
	"github.com/redstone-md/veil/core/internal/session"
)

// requiredRules compiles the deny policy a server advertised into the
// rules this client must send direct. Only presets this client ships
// ("preset:ru") count: a server's own entries could name anything, up
// to 0.0.0.0/0, and so take the user's traffic out of the tunnel. What
// is left out takes the tunnel, where the exit still refuses it.
func requiredRules(p session.DenyPolicy, logger *slog.Logger) *route.Rules {
	rules, err := route.New(knownPresets(p.Domains, logger), knownPresets(p.CIDRs, logger))
	if err != nil {
		logger.Warn("server deny policy ignored", "err", err)
		return nil
	}
	return rules
}

// knownPresets returns the entries that name a preset of this build.
func knownPresets(entries []string, logger *slog.Logger) []string {
	var out []string
	for _, e := range entries {
		name, isPreset := strings.CutPrefix(strings.ToLower(strings.TrimSpace(e)), "preset:")
		if _, known := route.Presets[name]; isPreset && known {
			out = append(out, e)
			continue
		}
		logger.Debug("server deny entry not honoured: not a known preset", "entry", e)
	}
	return out
}
