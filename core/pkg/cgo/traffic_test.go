// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import (
	"reflect"
	"slices"
	"testing"

	"github.com/redstone-md/veil/core/internal/client"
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
	if _, err := setTrafficOptions(cfg, `{"mimicry":"messaging","decoy":true}`); err != nil {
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
	if _, err := setTrafficOptions(&cfg, `{}`); err != nil {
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
		if _, err := setTrafficOptions(&cfg, `{"mimicry":"`+setting+`"}`); err != nil {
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
		if _, err := setTrafficOptions(&cfg, payload); err == nil {
			t.Errorf("%s: accepted", payload)
		}
	}
	if cfg.Mimicry != "video" || cfg.Decoy.Enabled {
		t.Fatalf("profile changed: mimicry %q, decoy %+v", cfg.Mimicry, cfg.Decoy)
	}
}

// TestSetTrafficOptionsTransport: a chosen transport becomes the
// client's choice and leaves the profile's endpoints whole, so each start
// and each directory the panel sends keep them; one the profile lacks is
// an error that leaves the profile as it was.
func TestSetTrafficOptionsTransport(t *testing.T) {
	both := []config.ClientServer{
		{Type: config.TransportReality, Addr: "203.0.113.7:443"},
		{Type: config.TransportQUIC, Addr: "203.0.113.7:18443"},
	}
	for _, transport := range []config.TransportType{"", config.TransportReality, config.TransportQUIC} {
		cfg := config.ClientConfig{Servers: both, ServerStaticKeyB64: "c2VydmVy"}
		choice, err := setTrafficOptions(&cfg, `{"transport":"`+string(transport)+`"}`)
		if err != nil {
			t.Errorf("%q: %v", transport, err)
		} else if choice.Transport != transport || !slices.Equal(cfg.Servers, both) {
			t.Errorf("%q: choice %+v, servers %+v", transport, choice, cfg.Servers)
		}
	}

	cfg := config.ClientConfig{Servers: both[:1], ServerStaticKeyB64: "c2VydmVy", Mimicry: "video"}
	if _, err := setTrafficOptions(&cfg, `{"transport":"wss"}`); err == nil {
		t.Error("a transport the profile lacks was accepted")
	}
	if len(cfg.Servers) != 1 || cfg.Mimicry != "video" {
		t.Errorf("profile changed: %+v", cfg)
	}
}

// multiNode is a profile of two groups: de-1 has Reality and QUIC, de-2
// and nl-1 QUIC only.
func multiNode() *config.ClientConfig {
	node := func(id, group string, types ...config.TransportType) config.ClientNode {
		n := config.ClientNode{ID: id, Name: id, Group: group, ServerStaticKeyB64: "c2VydmVy"}
		for _, typ := range types {
			n.Servers = append(n.Servers, config.ClientServer{Type: typ, Addr: id + ":443"})
		}
		return n
	}
	return &config.ClientConfig{Nodes: []config.ClientNode{
		node("de-1", "Germany", config.TransportReality, config.TransportQUIC),
		node("de-2", "Germany", config.TransportQUIC),
		node("nl-1", "Netherlands", config.TransportQUIC),
	}}
}

// TestGroupAndNodeOptions: a group or node the profile names becomes the
// client's choice; one it lacks is an error that leaves the profile as it
// was.
func TestGroupAndNodeOptions(t *testing.T) {
	cfg := multiNode()
	choice, err := setTrafficOptions(cfg, `{"group":"Germany","node":"de-2","mimicry":"video"}`)
	if err != nil {
		t.Fatal(err)
	}
	if choice != (client.NodeChoice{Group: "Germany", Node: "de-2"}) || cfg.Mimicry != "video" {
		t.Fatalf("choice %+v, mimicry %q", choice, cfg.Mimicry)
	}
	for _, payload := range []string{
		`{"group":"France","decoy":true,"mimicry":"browse"}`,
		`{"node":"fr-1","decoy":true,"mimicry":"browse"}`,
		`{"group":"Netherlands","node":"de-2","decoy":true,"mimicry":"browse"}`,
	} {
		if _, err := setTrafficOptions(cfg, payload); err == nil {
			t.Errorf("%s: accepted", payload)
		}
	}
	if cfg.Mimicry != "video" || cfg.Decoy.Enabled {
		t.Errorf("profile changed: mimicry %q, decoy %+v", cfg.Mimicry, cfg.Decoy)
	}
}

// TestTransportPerNode: in a multi-node profile a transport is checked
// against the chosen nodes; nodes without it only drop out of the choice.
func TestTransportPerNode(t *testing.T) {
	for payload, ok := range map[string]bool{
		`{"transport":"reality"}`:                       true,
		`{"transport":"reality","group":"Germany"}`:     true,
		`{"transport":"reality","group":"Netherlands"}`: false,
		`{"transport":"reality","node":"de-2"}`:         false,
		`{"transport":"wss"}`:                           false,
		`{"transport":"quic","group":"Netherlands"}`:    true,
	} {
		cfg := multiNode()
		_, err := setTrafficOptions(cfg, payload)
		if (err == nil) != ok {
			t.Errorf("%s: err = %v, want ok %v", payload, err, ok)
		}
		if !reflect.DeepEqual(cfg.Nodes, multiNode().Nodes) {
			t.Errorf("%s: the profile's nodes changed", payload)
		}
	}
}
