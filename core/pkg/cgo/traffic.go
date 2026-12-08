// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import (
	"encoding/json"
	"fmt"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/dpi/mimicry"
)

// trafficOptionsJSON is the veil_set_traffic_options payload: the
// user's traffic shaping (a mimicry profile, "" for off), cover
// traffic (decoy), transport choice and node choice, as the apps'
// settings store them. A key left out is off; no transport means every
// endpoint of the profile races as usual. Group names the group to
// connect through ("" = Auto, every node) and Node pins one node by ID,
// overriding Group (client.NodeChoice).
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

// setTrafficOptions writes the payload's traffic shaping and cover
// traffic over the profile's own and returns its node and transport
// choice, for the client to apply to every directory it gets. Within a
// multi-node profile a node without the chosen transport only drops out
// of the choice, and a group or node the profile lacks (a saved choice a
// profile update dropped) is read as Auto. A payload that does not fit
// the profile (an unknown mimicry value, or a transport no chosen node
// has) is an error and leaves cfg as it was.
func setTrafficOptions(cfg *config.ClientConfig, payload string) (client.NodeChoice, error) {
	var in trafficOptionsJSON
	if err := json.Unmarshal([]byte(payload), &in); err != nil {
		return client.NodeChoice{}, fmt.Errorf("traffic options payload: %w", err)
	}
	profile, ok := mimicrySettings[in.Mimicry]
	if !ok {
		profile = mimicry.Profile(in.Mimicry)
	}
	if !profile.Known() {
		return client.NodeChoice{}, fmt.Errorf("unknown mimicry profile %q", in.Mimicry)
	}
	choice := client.NodeChoice{Group: in.Group, Node: in.Node, Transport: in.Transport}
	if err := choice.Check(cfg.NodeList()); err != nil {
		return client.NodeChoice{}, err
	}
	cfg.Mimicry = string(profile)
	cfg.Decoy.Enabled = in.Decoy
	return choice, nil
}
