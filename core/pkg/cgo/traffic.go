// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import (
	"encoding/json"
	"fmt"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/dpi/mimicry"
)

// trafficOptionsJSON is the veil_set_traffic_options payload: the
// user's traffic shaping (a mimicry profile, "" for off) and cover
// traffic (decoy) choice, as the apps' settings store them. A key
// left out is off.
type trafficOptionsJSON struct {
	Mimicry string `json:"mimicry"`
	Decoy   bool   `json:"decoy"`
}

// mimicrySettings maps the apps' stored mimicry values that are not a
// profile's own name to that profile.
var mimicrySettings = map[string]mimicry.Profile{"msg": mimicry.ProfileMessaging}

// setTrafficOptions writes the payload's choice over the profile's own.
// An unknown mimicry value is an error and leaves cfg as it was.
func setTrafficOptions(cfg *config.ClientConfig, payload string) error {
	var in trafficOptionsJSON
	if err := json.Unmarshal([]byte(payload), &in); err != nil {
		return fmt.Errorf("traffic options payload: %w", err)
	}
	profile, ok := mimicrySettings[in.Mimicry]
	if !ok {
		profile = mimicry.Profile(in.Mimicry)
	}
	if !profile.Known() {
		return fmt.Errorf("unknown mimicry profile %q", in.Mimicry)
	}
	cfg.Mimicry = string(profile)
	cfg.Decoy.Enabled = in.Decoy
	return nil
}
