// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"log/slog"

	"github.com/redstone-md/veil/core/internal/route"
	"github.com/redstone-md/veil/core/internal/session"
)

// requiredRules compiles the deny policy a server advertised into the
// rules this client must send direct. An entry this build can't
// compile (a preset only a newer server knows) is skipped with a
// warning: its targets take the tunnel, and the exit refuses them.
func requiredRules(p session.DenyPolicy, logger *slog.Logger) *route.Rules {
	domains := compilable(p.Domains, logger, func(e string) error { _, err := route.New([]string{e}, nil); return err })
	cidrs := compilable(p.CIDRs, logger, func(e string) error { _, err := route.New(nil, []string{e}); return err })
	rules, err := route.New(domains, cidrs)
	if err != nil {
		logger.Warn("server deny policy ignored", "err", err)
		return nil
	}
	return rules
}

// compilable returns the entries compile accepts.
func compilable(entries []string, logger *slog.Logger, compile func(string) error) []string {
	var out []string
	for _, e := range entries {
		if err := compile(e); err != nil {
			logger.Warn("server deny entry skipped", "entry", e, "err", err)
			continue
		}
		out = append(out, e)
	}
	return out
}
