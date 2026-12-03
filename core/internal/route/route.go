// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package route matches connection targets against domain-suffix and
// IP-network rules.
//
// One rule engine serves every role that needs to sort targets: a
// relay bridge sends matching targets direct instead of on to the
// exit, an exit refuses matching targets, and a client dials matching
// targets itself instead of through the tunnel.
//
// The typical rule set is "preset:ru": domestic Russian services
// (banks, Gosuslugi, marketplaces, Yandex, VK) blacklist foreign IPs,
// so they must never be reached from an exit abroad.
package route

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/redstone-md/veil/core/internal/frame"
)

// Rules is an immutable set of matching rules.
type Rules struct {
	suffixes map[string]struct{} // lower-case, no leading dot
	prefixes []netip.Prefix
}

// Preset is a named rule bundle. Its Domains are used where
// "preset:<name>" appears in a domain list, its CIDRs where it
// appears in a network list.
type Preset struct {
	Domains []string
	CIDRs   []string
}

// Presets are the rule bundles usable as "preset:<name>" entries.
var Presets = map[string]Preset{
	// Russian TLDs plus large domestic services that live on other
	// TLDs.
	"ru": {
		Domains: []string{
			"ru", "su", "xn--p1ai", "xn--80adxhks", "moscow", "tatar", "xn--d1acj3b",
			"yandex.net", "yandex.com", "yastatic.net", "yandex.cloud", "ya.cc",
			"vk.com", "vk.me", "vkuser.net", "userapi.com", "vk-cdn.net", "mycdn.me",
			"vkvideo.ru", "max.ru", "avito.st", "ozone.ru", "wbbasket.ru",
			"sberbank.com", "tbank-online.com", "gosuslugi.ru",
		},
	},
}

// New compiles domain suffixes ("ru", ".ru", "yandex.net", or
// "preset:ru") and networks ("10.0.0.0/8", "2a02:6b8::/32", a bare
// IP, or "preset:ru").
func New(domains, cidrs []string) (*Rules, error) {
	r := &Rules{suffixes: map[string]struct{}{}}
	domains, err := expand(domains, func(p Preset) []string { return p.Domains })
	if err != nil {
		return nil, err
	}
	cidrs, err = expand(cidrs, func(p Preset) []string { return p.CIDRs })
	if err != nil {
		return nil, err
	}
	for _, d := range domains {
		d = strings.Trim(strings.ToLower(strings.TrimSpace(d)), ".")
		if d != "" {
			r.suffixes[d] = struct{}{}
		}
	}
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if !strings.Contains(c, "/") {
			a, err := netip.ParseAddr(c)
			if err != nil {
				return nil, fmt.Errorf("route: bad address %q: %w", c, err)
			}
			r.prefixes = append(r.prefixes, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("route: bad CIDR %q: %w", c, err)
		}
		r.prefixes = append(r.prefixes, p.Masked())
	}
	return r, nil
}

// expand replaces "preset:<name>" entries with the part of the preset
// that pick selects.
func expand(entries []string, pick func(Preset) []string) ([]string, error) {
	var out []string
	for _, e := range entries {
		name, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(e)), "preset:")
		if !ok {
			out = append(out, e)
			continue
		}
		p, ok := Presets[name]
		if !ok {
			return nil, fmt.Errorf("route: unknown preset %q", name)
		}
		out = append(out, pick(p)...)
	}
	return out, nil
}

// Empty reports whether no rule is configured.
func (r *Rules) Empty() bool { return r == nil || (len(r.suffixes) == 0 && len(r.prefixes) == 0) }

// Match reports whether target matches a rule, and which: the domain
// suffix ("ru") or the network ("77.88.0.0/18"). A domain target is
// matched by name only; resolve it and use MatchAddr to check where
// it points.
func (r *Rules) Match(target frame.Address) (rule string, ok bool) {
	if r == nil {
		return "", false
	}
	if target.Host != "" {
		if a, err := netip.ParseAddr(target.Host); err == nil {
			return r.MatchAddr(a)
		}
		h := strings.ToLower(strings.TrimSuffix(target.Host, "."))
		for {
			if _, ok := r.suffixes[h]; ok {
				return h, true
			}
			i := strings.IndexByte(h, '.')
			if i < 0 {
				return "", false
			}
			h = h[i+1:]
		}
	}
	if a, ok := netip.AddrFromSlice(target.IP); ok {
		return r.MatchAddr(a)
	}
	return "", false
}

// MatchAddr reports whether a lies in a rule network, and which.
func (r *Rules) MatchAddr(a netip.Addr) (rule string, ok bool) {
	if r == nil {
		return "", false
	}
	a = a.Unmap()
	for _, p := range r.prefixes {
		if p.Contains(a) {
			return p.String(), true
		}
	}
	return "", false
}
