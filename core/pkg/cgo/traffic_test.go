// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import "testing"

// TestLoadConfigReadsTrafficSettings: the desktop and mobile clients
// write the user's traffic shaping and cover traffic choice into a
// share link as Mimicry and Decoy.Enabled (clients/*/src/traffic.js).
// The link is that code's output for mimicry "msg" and decoy on.
func TestLoadConfigReadsTrafficSettings(t *testing.T) {
	cfg, err := loadConfig("veil://eyJTZXJ2ZXJzIjpbeyJUeXBlIjoicmVhbGl0eSIsIkFkZHIiOiIyMDMuMC4xMTMuNzo0NDMifV0sIlNlcnZlclN0YXRpY0tleUI2NCI6ImMyVnlkbVZ5IiwiU3RhdGljS2V5SW5saW5lQjY0IjoiWTJ4cFpXNTAiLCJNaW1pY3J5IjoibWVzc2FnaW5nIiwiRGVjb3kiOnsiRW5hYmxlZCI6dHJ1ZSwiUmVnaW9uIjoicnUifX0")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Mimicry != "messaging" || !cfg.Decoy.Enabled || cfg.Decoy.Region != "ru" {
		t.Fatalf("mimicry %q, decoy %+v", cfg.Mimicry, cfg.Decoy)
	}
}
