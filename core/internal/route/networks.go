// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package route

import (
	"fmt"
	"net/netip"

	"go4.org/netipx"
)

// Family selects an IP address family. Its values match the 4 and 6
// libveil already uses for packet families.
type Family int

const (
	IPv4 Family = 4
	IPv6 Family = 6
)

// space returns the family's whole address space.
func (f Family) space() (netip.Prefix, error) {
	switch f {
	case IPv4:
		return netip.PrefixFrom(netip.IPv4Unspecified(), 0), nil
	case IPv6:
		return netip.PrefixFrom(netip.IPv6Unspecified(), 0), nil
	}
	return netip.Prefix{}, fmt.Errorf("route: unknown address family %d", f)
}

// Networks returns the networks of family f that the network entries
// ("10.0.0.0/8", a bare IP, or "preset:ru") cover, merged into the
// fewest CIDRs and sorted. A platform excludes these from its tunnel
// to send them direct.
func Networks(entries []string, f Family) ([]netip.Prefix, error) {
	set, space, err := networkSet(entries, f)
	if err != nil {
		return nil, err
	}
	var b netipx.IPSetBuilder
	b.AddPrefix(space)
	b.Intersect(set)
	return prefixes(&b)
}

// Complement returns the networks of family f that the network entries
// do not cover, merged into the fewest CIDRs and sorted: the routes to
// give a tunnel on a platform that can add routes but not exclude them
// (Android before 13). To keep more off the tunnel, such as LAN
// ranges, add them to entries.
func Complement(entries []string, f Family) ([]netip.Prefix, error) {
	set, space, err := networkSet(entries, f)
	if err != nil {
		return nil, err
	}
	var b netipx.IPSetBuilder
	b.AddPrefix(space)
	b.RemoveSet(set)
	return prefixes(&b)
}

// networkSet returns the addresses entries cover and family f's
// whole address space.
func networkSet(entries []string, f Family) (*netipx.IPSet, netip.Prefix, error) {
	space, err := f.space()
	if err != nil {
		return nil, netip.Prefix{}, err
	}
	parsed, err := parseNetworks(entries)
	if err != nil {
		return nil, netip.Prefix{}, err
	}
	var b netipx.IPSetBuilder
	for _, p := range parsed {
		b.AddPrefix(p)
	}
	set, err := b.IPSet()
	return set, space, err
}

// prefixes returns the fewest CIDRs that cover b's set, sorted.
func prefixes(b *netipx.IPSetBuilder) ([]netip.Prefix, error) {
	set, err := b.IPSet()
	if err != nil {
		return nil, err
	}
	return set.Prefixes(), nil
}
