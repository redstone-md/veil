// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import (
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
	if err := setTrafficOptions(cfg, `{"mimicry":"messaging","decoy":true}`); err != nil {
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
	if err := setTrafficOptions(&cfg, `{}`); err != nil {
		t.Fatal(err)
	}
	if cfg.Mimicry != "" || cfg.Decoy != (config.DecoyConfig{Region: "ru"}) {
		t.Fatalf("mimicry %q, decoy %+v", cfg.Mimicry, cfg.Decoy)
	}
}

// TestSetTrafficOptionsRejects: a payload core can't apply is an error
// and leaves the profile as it was.
func TestSetTrafficOptionsRejects(t *testing.T) {
	cfg := config.ClientConfig{Mimicry: "video"}
	for _, payload := range []string{`{"mimicry":"msg","decoy":true}`, `not json`} {
		if err := setTrafficOptions(&cfg, payload); err == nil {
			t.Errorf("%s: accepted", payload)
		}
	}
	if cfg.Mimicry != "video" || cfg.Decoy.Enabled {
		t.Fatalf("profile changed: mimicry %q, decoy %+v", cfg.Mimicry, cfg.Decoy)
	}
}
