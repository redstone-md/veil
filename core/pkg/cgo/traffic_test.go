// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import "testing"

// TestLoadConfigReadsTrafficSettings: the desktop and mobile clients
// write the user's traffic shaping and cover traffic choice into a
// profile as Mimicry and Decoy.Enabled (clients/*/src/traffic.js).
func TestLoadConfigReadsTrafficSettings(t *testing.T) {
	cfg, err := loadConfig(`{"Servers":[{"Type":"reality","Addr":"203.0.113.7:443"}],` +
		`"ServerStaticKeyB64":"c2VydmVy","StaticKeyInlineB64":"Y2xpZW50",` +
		`"Mimicry":"messaging","Decoy":{"Enabled":true,"Region":"ru"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Mimicry != "messaging" || !cfg.Decoy.Enabled || cfg.Decoy.Region != "ru" {
		t.Fatalf("mimicry %q, decoy %+v", cfg.Mimicry, cfg.Decoy)
	}
}
