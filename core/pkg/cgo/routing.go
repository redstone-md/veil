// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/redstone-md/veil/core/internal/config"
)

// directRulesJSON is the veil_add_direct_rules payload. Its keys match
// the client.yaml routing block, so the C ABI never sees Go field names.
type directRulesJSON struct {
	DirectDomains []string `json:"direct_domains"`
	DirectCIDRs   []string `json:"direct_cidrs"`
}

// addDirectRules adds the payload's rules to cfg.Routing, keeping the
// rules the profile already lists. Rules the router can't compile are
// an error and leave cfg as it was.
func addDirectRules(cfg *config.ClientConfig, payload string) error {
	var in directRulesJSON
	if err := json.Unmarshal([]byte(payload), &in); err != nil {
		return fmt.Errorf("direct rules payload: %w", err)
	}
	merged := config.DirectRules{
		DirectDomains: union(cfg.Routing.DirectDomains, in.DirectDomains),
		DirectCIDRs:   union(cfg.Routing.DirectCIDRs, in.DirectCIDRs),
	}
	if _, err := merged.Rules(); err != nil {
		return fmt.Errorf("direct rules: %w", err)
	}
	cfg.Routing = merged
	return nil
}

// union returns a new list: list followed by the entries of add it lacks.
func union(list, add []string) []string {
	out := slices.Clone(list)
	for _, s := range add {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
