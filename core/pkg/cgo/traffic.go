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
// user's traffic shaping (a mimicry profile, "" for off), cover
// traffic (decoy), transport choice and node choice, as the apps'
// settings store them. A key left out is off; no transport means every
// endpoint of the profile races as usual. Group names the group to
// connect through ("" = Auto, every node) and Node pins one node by ID,
// overriding Group.
type trafficOptionsJSON struct {
	Mimicry   string               `json:"mimicry"`
	Decoy     bool                 `json:"decoy"`
	Transport config.TransportType `json:"transport"`
	Group     string               `json:"group"`
	Node      string               `json:"node"`
}

// mimicrySettings maps the apps' stored mimicry values that are not a
// profile's own name to that profile.
var mimicrySettings = map[string]mimicry.Profile{"msg": mimicry.ProfileMessaging}

// setTrafficOptions writes the payload's choice over the profile's own.
// servers is the profile's full list, which a chosen transport narrows,
// so a later call can choose again or go back to every endpoint. An
// unknown mimicry value is an error and leaves cfg as it was.
func setTrafficOptions(cfg *config.ClientConfig, servers []config.ClientServer, payload string) error {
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
	kept, err := serversOver(servers, in.Transport)
	if err != nil {
		return err
	}
	cfg.Servers = kept
	cfg.Mimicry = string(profile)
	cfg.Decoy.Enabled = in.Decoy
	return nil
}

// serversOver keeps the servers of transport t, or all of them when t
// is "". The apps offer a transport only when the profile has it, so a
// profile without one is an error, not a silent switch to the others.
func serversOver(servers []config.ClientServer, t config.TransportType) ([]config.ClientServer, error) {
	if t == "" {
		return servers, nil
	}
	var kept []config.ClientServer
	for _, s := range servers {
		if s.Type == t {
			kept = append(kept, s)
		}
	}
	if len(kept) == 0 {
		return nil, fmt.Errorf("this server has no %q endpoint", t)
	}
	return kept, nil
}
