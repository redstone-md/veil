// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package forward

import (
	"errors"
	"net/netip"
	"testing"
)

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "77.88.8.8": true, "2a00:1450:4001::1": true,
		"127.0.0.1": false, "10.1.2.3": false, "192.168.1.1": false, "172.16.0.1": false,
		"169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "::1": false,
		"fe80::1": false, "fd00::1": false, "224.0.0.1": false, "::ffff:127.0.0.1": false,
		"0.1.2.3": false, "198.18.0.1": false, "240.0.0.1": false, "192.0.0.170": false,
		"::7f00:1": false, "64:ff9b::a00:1": false, "2002:7f00:1::": false, "fec0::1": false, "2001::1": false,
	} {
		if got := IsPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: got %v want %v", addr, got, want)
		}
	}
	if err := denyNonPublic("tcp", "127.0.0.1:22", nil); !errors.Is(err, errNonPublic) {
		t.Errorf("loopback dial allowed: %v", err)
	}
	if err := denyNonPublic("tcp", "1.1.1.1:443", nil); err != nil {
		t.Errorf("public dial denied: %v", err)
	}
}
