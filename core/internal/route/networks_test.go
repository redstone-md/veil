// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package route

import (
	"net/netip"
	"slices"
	"testing"

	"go4.org/netipx"
)

func TestNetworksAggregatesOneFamily(t *testing.T) {
	entries := []string{"10.0.0.0/9", "10.128.0.0/9", "10.1.2.0/24", "192.0.2.7", "2a02:6b8::/33", "2a02:6b8:8000::/33"}
	cases := map[Family][]string{
		IPv4: {"10.0.0.0/8", "192.0.2.7/32"},
		IPv6: {"2a02:6b8::/32"},
	}
	for family, want := range cases {
		got, err := Networks(entries, family)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cidrStrings(got), want) {
			t.Errorf("IPv%d: got %v want %v", family, got, want)
		}
	}
}

func TestComplementWithNetworksTilesTheAddressSpace(t *testing.T) {
	entries := []string{"preset:ru", "10.0.0.0/8", "192.168.0.0/16", "192.0.2.7", "fd00::/8", "2001:db8::1"}
	for _, family := range []Family{IPv4, IPv6} {
		direct, err := Networks(entries, family)
		if err != nil {
			t.Fatal(err)
		}
		tunnel, err := Complement(entries, family)
		if err != nil {
			t.Fatal(err)
		}
		assertTiles(t, family, slices.Concat(direct, tunnel))
	}
}

func TestRuPresetSetsAreCompact(t *testing.T) {
	inRussia := []string{"77.88.0.1", "77.88.63.255", "87.240.128.1", "2a02:6b8::1"} // Yandex, VK
	abroad := []string{"8.8.8.8", "1.1.1.1", "94.130.74.148", "2001:4860:4860::8888"}
	for _, family := range []Family{IPv4, IPv6} {
		direct, err := Networks([]string{"preset:ru"}, family)
		if err != nil {
			t.Fatal(err)
		}
		tunnel, err := Complement([]string{"preset:ru"}, family)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("preset:ru IPv%d: %d direct networks, %d tunnel routes", family, len(direct), len(tunnel))
		assertCompact(t, direct)
		assertCompact(t, tunnel)
		for _, addr := range inRussia {
			if a := netip.MustParseAddr(addr); a.BitLen() == bits(family) && covers(tunnel, a) {
				t.Errorf("IPv%d tunnel routes cover Russian %s", family, addr)
			}
		}
		for _, addr := range abroad {
			if a := netip.MustParseAddr(addr); a.BitLen() == bits(family) && !covers(tunnel, a) {
				t.Errorf("IPv%d tunnel routes miss %s", family, addr)
			}
		}
	}
}

func TestComplementOfNothingIsEverything(t *testing.T) {
	cases := map[Family]string{IPv4: "0.0.0.0/0", IPv6: "::/0"}
	for family, want := range cases {
		got, err := Complement(nil, family)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cidrStrings(got), []string{want}) {
			t.Errorf("IPv%d: got %v want [%s]", family, got, want)
		}
	}
}

func TestNetworksRejectBadInput(t *testing.T) {
	cases := []struct {
		entries []string
		family  Family
	}{
		{[]string{"preset:nope"}, IPv4},
		{[]string{"10.0.0.0/33"}, IPv4},
		{[]string{"not-an-ip"}, IPv6},
		{[]string{"10.0.0.0/8"}, Family(5)},
	}
	for _, c := range cases {
		if _, err := Networks(c.entries, c.family); err == nil {
			t.Errorf("Networks(%v, %d) accepted", c.entries, c.family)
		}
		if _, err := Complement(c.entries, c.family); err == nil {
			t.Errorf("Complement(%v, %d) accepted", c.entries, c.family)
		}
	}
}

// assertCompact checks that sorted prefixes neither overlap nor hold
// two halves of one wider network, which would merge into it.
func assertCompact(t *testing.T, prefixes []netip.Prefix) {
	t.Helper()
	for i := 1; i < len(prefixes); i++ {
		a, b := prefixes[i-1], prefixes[i]
		if netipx.PrefixLastIP(a).Compare(b.Addr()) >= 0 {
			t.Fatalf("%s and %s overlap or are unsorted", a, b)
		}
		if a.Bits() == b.Bits() && a.Bits() > 0 {
			if pa, _ := a.Addr().Prefix(a.Bits() - 1); pa.Contains(b.Addr()) {
				t.Fatalf("%s and %s merge into %s", a, b, pa)
			}
		}
	}
}

func covers(prefixes []netip.Prefix, a netip.Addr) bool {
	return slices.ContainsFunc(prefixes, func(p netip.Prefix) bool { return p.Contains(a) })
}

func bits(f Family) int {
	if f == IPv6 {
		return 128
	}
	return 32
}

// assertTiles checks that prefixes cover family's whole address space
// exactly once: sorted by address, each starts right after the last
// one ends, from the zero address up to all-ones.
func assertTiles(t *testing.T, family Family, prefixes []netip.Prefix) {
	t.Helper()
	slices.SortFunc(prefixes, func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) })
	next := netip.IPv4Unspecified()
	if family == IPv6 {
		next = netip.IPv6Unspecified()
	}
	for _, p := range prefixes {
		if p.Addr().BitLen() != next.BitLen() {
			t.Fatalf("IPv%d: %s is of the wrong family", family, p)
		}
		if p.Addr() != next {
			t.Fatalf("IPv%d: %s starts at %s, want %s (gap or overlap)", family, p, p.Addr(), next)
		}
		next = netipx.PrefixLastIP(p).Next()
	}
	if next.IsValid() {
		t.Fatalf("IPv%d: addresses from %s on are not covered", family, next)
	}
}

func cidrStrings(prefixes []netip.Prefix) []string {
	out := make([]string, len(prefixes))
	for i, p := range prefixes {
		out[i] = p.String()
	}
	return out
}
