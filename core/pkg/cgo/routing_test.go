// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import (
	"slices"
	"testing"

	"github.com/redstone-md/veil/core/internal/config"
)

// TestAddDirectRulesPreset: the desktop's "Russian sites bypass the
// VPN" toggle sends preset:ru for both lists.
func TestAddDirectRulesPreset(t *testing.T) {
	var cfg config.ClientConfig
	err := addDirectRules(&cfg, `{"direct_domains":["preset:ru"],"direct_cidrs":["preset:ru"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Routing.DirectDomains, []string{"preset:ru"}) ||
		!slices.Equal(cfg.Routing.DirectCIDRs, []string{"preset:ru"}) {
		t.Fatalf("routing = %+v", cfg.Routing)
	}
}

// TestAddDirectRulesRejectsBadRules: a rule the router can't compile
// is an error and leaves the profile's routing as it was.
func TestAddDirectRulesRejectsBadRules(t *testing.T) {
	cfg := config.ClientConfig{Routing: config.DirectRules{DirectDomains: []string{"example.ru"}}}
	for _, payload := range []string{
		`{"direct_domains":["preset:nowhere"]}`,
		`{"direct_cidrs":["10.0.0.0/99"]}`,
		`not json`,
	} {
		if err := addDirectRules(&cfg, payload); err == nil {
			t.Errorf("%s: accepted", payload)
		}
	}
	if !slices.Equal(cfg.Routing.DirectDomains, []string{"example.ru"}) || cfg.Routing.DirectCIDRs != nil {
		t.Fatalf("routing changed: %+v", cfg.Routing)
	}
}

// TestAddDirectRulesKeepsProfileRules: rules the profile's own YAML
// lists stay, and a rule given twice is listed once.
func TestAddDirectRulesKeepsProfileRules(t *testing.T) {
	cfg := config.ClientConfig{Routing: config.DirectRules{
		DirectDomains: []string{"example.ru", "preset:ru"},
		DirectCIDRs:   []string{"10.0.0.0/8"},
	}}
	err := addDirectRules(&cfg, `{"direct_domains":["preset:ru"],"direct_cidrs":["preset:ru"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Routing.DirectDomains, []string{"example.ru", "preset:ru"}) ||
		!slices.Equal(cfg.Routing.DirectCIDRs, []string{"10.0.0.0/8", "preset:ru"}) {
		t.Fatalf("routing = %+v", cfg.Routing)
	}
}
