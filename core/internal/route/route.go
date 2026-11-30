// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package route decides, on a relay bridge, which targets leave the
// bridge directly and which travel on to the exit.
//
// The typical use is a bridge inside Russia: domestic services (banks,
// Gosuslugi, marketplaces, Yandex, VK) often refuse foreign IPs or are
// simply faster reached from the bridge itself, so they go "direct";
// everything else goes through the exit abroad.
package route

import (
	"fmt"
	"net/netip"
	"strings"

	"github.com/redstone-md/veil/core/internal/frame"
)

// Rules is an immutable set of direct-routing rules.
type Rules struct {
	suffixes map[string]struct{} // lower-case, no leading dot
	prefixes []netip.Prefix
}

// Presets are named rule bundles usable in configuration as
// "preset:<name>" entries of direct_domains.
var Presets = map[string][]string{
	// Russian TLDs plus large domestic services that live on other
	// TLDs. IP-addressed targets (TUN mode resolves names on the
	// device) are not covered by domain rules; list their networks
	// in direct_cidrs.
	"ru": {
		"ru", "su", "xn--p1ai", "xn--80adxhks", "moscow", "tatar", "xn--d1acj3b",
		"yandex.net", "yandex.com", "yastatic.net", "yandex.cloud", "ya.cc",
		"vk.com", "vk.me", "vkuser.net", "userapi.com", "vk-cdn.net", "mycdn.me",
		"vkvideo.ru", "max.ru", "avito.st", "ozone.ru", "wbbasket.ru",
		"sberbank.com", "tbank-online.com", "gosuslugi.ru",
	},
}

// New compiles domain suffixes ("ru", ".ru", "yandex.net", or
// "preset:ru") and CIDRs ("10.0.0.0/8", "2a02:6b8::/32", or a bare IP).
func New(domains, cidrs []string) (*Rules, error) {
	r := &Rules{suffixes: map[string]struct{}{}}
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if name, ok := strings.CutPrefix(d, "preset:"); ok {
			p, ok := Presets[name]
			if !ok {
				return nil, fmt.Errorf("route: unknown preset %q", name)
			}
			for _, s := range p {
				r.suffixes[s] = struct{}{}
			}
			continue
		}
		d = strings.Trim(d, ".")
		if d == "" {
			continue
		}
		r.suffixes[d] = struct{}{}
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

// Empty reports whether no rule is configured.
func (r *Rules) Empty() bool { return r == nil || (len(r.suffixes) == 0 && len(r.prefixes) == 0) }

// Direct reports whether target should be dialed from this host.
func (r *Rules) Direct(target frame.Address) bool {
	if r == nil {
		return false
	}
	if target.Host != "" {
		if a, err := netip.ParseAddr(target.Host); err == nil {
			return r.directIP(a)
		}
		h := strings.ToLower(strings.TrimSuffix(target.Host, "."))
		for {
			if _, ok := r.suffixes[h]; ok {
				return true
			}
			i := strings.IndexByte(h, '.')
			if i < 0 {
				return false
			}
			h = h[i+1:]
		}
	}
	if a, ok := netip.AddrFromSlice(target.IP); ok {
		return r.directIP(a)
	}
	return false
}

func (r *Rules) directIP(a netip.Addr) bool {
	a = a.Unmap()
	for _, p := range r.prefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
