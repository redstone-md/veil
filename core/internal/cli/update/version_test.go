// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package update

import "testing"

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		latest, current string
		want            int
	}{
		{"v0.2.0", "0.1.9", 1},
		{"v0.1.0", "0.2.0", -1}, // downgrade
		{"v0.2.0", "v0.2.0", 0},
		{"v0.10.0", "v0.9.0", 1}, // not lexical
		{"v1.0.0", "v1.0.0-rc.1", 1},
		{"v0.2.0", "dev", 1},
		{"garbage", "v0.1.0", -1},
	} {
		if got := compareVersions(c.latest, c.current); got != c.want {
			t.Errorf("compare(%q,%q) = %d, want %d", c.latest, c.current, got, c.want)
		}
	}
}
