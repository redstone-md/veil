// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package config

import "testing"

// TestExampleConfigsLoad keeps the shipped example configurations in
// sync with the parser and validator.
func TestExampleConfigsLoad(t *testing.T) {
	for _, p := range []string{
		"../../../deploy/docker/server.example.yaml",
		"../../../deploy/docker/bridge.example.yaml",
	} {
		cfg, err := LoadServer(p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if p[len(p)-19:] == "bridge.example.yaml" {
			if len(cfg.Upstreams) != 1 || cfg.Upstreams[0].Connections != 2 || !cfg.Transports[0].Tunnel {
				t.Fatalf("bridge example parsed wrong: %+v", cfg)
			}
		}
	}
}
