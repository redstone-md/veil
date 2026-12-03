// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"log/slog"
	"net"
	"testing"

	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/session"
)

// TestRequiredRulesTrustOnlyKnownPresets: a server can only make the
// client send direct what a preset this client ships names. Its own
// entries, however broad, and presets this build lacks route nothing.
func TestRequiredRulesTrustOnlyKnownPresets(t *testing.T) {
	rules := requiredRules(session.DenyPolicy{
		Domains: []string{"com", "preset:mars", "preset:ru", "example.org"},
		CIDRs:   []string{"0.0.0.0/0", "::/0", "preset:mars", "PRESET:RU"},
	}, slog.Default())

	for target, direct := range map[string]bool{
		"bank.ru":         true,  // preset:ru domain
		"77.88.8.8":       true,  // preset:ru network (Yandex)
		"example.com":     false, // bare gTLD the server listed itself
		"www.example.org": false,
		"8.8.8.8":         false, // inside 0.0.0.0/0
		"2001:db8::1":     false, // inside ::/0
	} {
		a := frame.Address{Host: target, Port: 443}
		if ip := net.ParseIP(target); ip != nil {
			a = frame.Address{IP: ip, Port: 443}
		}
		if _, got := rules.Match(a); got != direct {
			t.Errorf("%s: direct = %v, want %v", target, got, direct)
		}
	}

	if r := requiredRules(session.DenyPolicy{Domains: []string{"com"}, CIDRs: []string{"0.0.0.0/0"}}, slog.Default()); !r.Empty() {
		t.Error("a policy without a known preset still produced required rules")
	}
}
