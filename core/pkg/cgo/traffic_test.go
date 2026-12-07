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

// testLink is a share link to 203.0.113.7:443 with no traffic settings.
const testLink = "veil://eyJTZXJ2ZXJzIjpbeyJUeXBlIjoicmVhbGl0eSIsIkFkZHIiOiIyMDMuMC4xMTMuNzo0NDMifV0sIlNlcnZlclN0YXRpY0tleUI2NCI6ImMyVnlkbVZ5IiwiU3RhdGljS2V5SW5saW5lQjY0IjoiWTJ4cFpXNTAifQ"

// TestSetTrafficOptions: the user's traffic shaping and cover traffic
// choice reaches a profile loaded from a share link.
func TestSetTrafficOptions(t *testing.T) {
	cfg, err := loadConfig(testLink)
	if err != nil {
		t.Fatal(err)
	}
	if err := setTrafficOptions(cfg, cfg.Servers, `{"mimicry":"messaging","decoy":true}`); err != nil {
		t.Fatal(err)
	}
	if cfg.Mimicry != "messaging" || !cfg.Decoy.Enabled {
		t.Fatalf("mimicry %q, decoy %+v", cfg.Mimicry, cfg.Decoy)
	}
}

// TestSetTrafficOptionsOff: a key left out is off, over what a YAML
// profile says; the profile's other decoy settings stay.
func TestSetTrafficOptionsOff(t *testing.T) {
	cfg := config.ClientConfig{Mimicry: "video", Decoy: config.DecoyConfig{Enabled: true, Region: "ru"}}
	if err := setTrafficOptions(&cfg, cfg.Servers, `{}`); err != nil {
		t.Fatal(err)
	}
	if cfg.Mimicry != "" || cfg.Decoy != (config.DecoyConfig{Region: "ru"}) {
		t.Fatalf("mimicry %q, decoy %+v", cfg.Mimicry, cfg.Decoy)
	}
}

// TestSetTrafficOptionsTakesSettingValues: hosts pass the values their
// settings store as they are; "msg", the apps' name for messaging,
// is that profile.
func TestSetTrafficOptionsTakesSettingValues(t *testing.T) {
	for setting, profile := range map[string]string{"": "", "browse": "browse", "video": "video", "msg": "messaging", "messaging": "messaging"} {
		var cfg config.ClientConfig
		if err := setTrafficOptions(&cfg, cfg.Servers, `{"mimicry":"`+setting+`"}`); err != nil {
			t.Errorf("%q: %v", setting, err)
		} else if cfg.Mimicry != profile {
			t.Errorf("%q became %q, want %q", setting, cfg.Mimicry, profile)
		}
	}
}

// TestSetTrafficOptionsRejects: a payload core can't apply, an unknown
// mimicry value included, is an error and leaves the profile as it was.
func TestSetTrafficOptionsRejects(t *testing.T) {
	cfg := config.ClientConfig{Mimicry: "video"}
	for _, payload := range []string{`{"mimicry":"turbo","decoy":true}`, `not json`} {
		if err := setTrafficOptions(&cfg, cfg.Servers, payload); err == nil {
			t.Errorf("%s: accepted", payload)
		}
	}
	if cfg.Mimicry != "video" || cfg.Decoy.Enabled {
		t.Fatalf("profile changed: mimicry %q, decoy %+v", cfg.Mimicry, cfg.Decoy)
	}
}

// TestSetTrafficOptionsTransport: a chosen transport keeps only the
// profile's endpoints of that type; one the profile lacks is an error
// that leaves the profile as it was.
func TestSetTrafficOptionsTransport(t *testing.T) {
	both := []config.ClientServer{
		{Type: config.TransportReality, Addr: "203.0.113.7:443"},
		{Type: config.TransportQUIC, Addr: "203.0.113.7:18443"},
	}
	for _, tc := range []struct {
		transport string
		want      []config.ClientServer
	}{
		{"", both},
		{"reality", both[:1]},
		{"quic", both[1:]},
	} {
		cfg := config.ClientConfig{Servers: both}
		if err := setTrafficOptions(&cfg, cfg.Servers, `{"transport":"`+tc.transport+`"}`); err != nil {
			t.Errorf("%q: %v", tc.transport, err)
		} else if !slices.Equal(cfg.Servers, tc.want) {
			t.Errorf("%q kept %+v, want %+v", tc.transport, cfg.Servers, tc.want)
		}
	}

	// Choosing again starts from the profile's list, not the last choice.
	cfg := config.ClientConfig{Servers: both}
	for _, transport := range []string{"quic", "reality", ""} {
		if err := setTrafficOptions(&cfg, both, `{"transport":"`+transport+`"}`); err != nil {
			t.Fatalf("%q after another choice: %v", transport, err)
		}
	}
	if !slices.Equal(cfg.Servers, both) {
		t.Errorf("back to Auto kept %+v, want %+v", cfg.Servers, both)
	}

	cfg = config.ClientConfig{Servers: both[:1], Mimicry: "video"}
	if err := setTrafficOptions(&cfg, cfg.Servers, `{"transport":"wss"}`); err == nil {
		t.Error("a transport the profile lacks was accepted")
	}
	if len(cfg.Servers) != 1 || cfg.Mimicry != "video" {
		t.Errorf("profile changed: %+v", cfg)
	}
}
