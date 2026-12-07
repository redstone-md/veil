// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package route

import (
	"net"
	"net/netip"
	"testing"

	"github.com/redstone-md/veil/core/internal/frame"
)

func TestMatch(t *testing.T) {
	r, err := New([]string{"preset:ru", ".example.org", "Corp.Local."}, []string{"10.0.0.0/8", "2a02:6b8::/32", "1.2.3.4"})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		"yandex.ru": true, "www.gosuslugi.ru": true, "xn--80ajghhoc2aj1c8b.xn--p1ai": true,
		"im.vk.com": true, "example.org": true, "a.b.example.org": true, "corp.local": true,
		"google.com": false, "notru": false, "ru.com": false, "yandex.ru.evil.com": false,
		"10.1.2.3": true, "11.0.0.1": false, "2a02:6b8::1": true, "1.2.3.4": true,
	}
	for host, want := range cases {
		if got := matches(r, frame.Address{Host: host, Port: 443}); got != want {
			t.Errorf("%s: got %v want %v", host, got, want)
		}
	}
	if !matches(r, frame.Address{IP: net.ParseIP("10.9.9.9"), Port: 1}) {
		t.Error("IP target in CIDR not matched")
	}
	if matches(r, frame.Address{IP: net.ParseIP("8.8.8.8"), Port: 1}) {
		t.Error("8.8.8.8 matched")
	}
	if _, err := New([]string{"preset:nope"}, nil); err == nil {
		t.Error("unknown preset accepted")
	}
	var nilRules *Rules
	if matches(nilRules, frame.Address{Host: "yandex.ru"}) {
		t.Error("nil rules match")
	}
}

func matches(r *Rules, a frame.Address) bool {
	_, ok := r.Match(a)
	return ok
}

func TestMatchNamesTheRule(t *testing.T) {
	r, err := New([]string{"example.org"}, []string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	if rule, _ := r.Match(frame.Address{Host: "a.example.org"}); rule != "example.org" {
		t.Errorf("domain rule = %q", rule)
	}
	if rule, _ := r.Match(frame.Address{Host: "10.1.2.3"}); rule != "10.0.0.0/8" {
		t.Errorf("network rule = %q", rule)
	}
}

// TestIPv4MappedNetworks: a network written in IPv4-mapped IPv6 form
// holds the IPv4 addresses it maps, in either spelling.
func TestIPv4MappedNetworks(t *testing.T) {
	r, err := New(nil, []string{"::ffff:10.0.0.0/104", "::ffff:1.2.3.4"})
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"10.1.2.3", "::ffff:10.1.2.3", "1.2.3.4"} {
		if !matches(r, frame.Address{Host: host}) {
			t.Errorf("%s not matched", host)
		}
	}
	if matches(r, frame.Address{Host: "11.0.0.1"}) {
		t.Error("11.0.0.1 matched")
	}
	if _, err := New(nil, []string{"::ffff:0:0/95"}); err == nil {
		t.Error("a mapped network wider than the IPv4 space was accepted")
	}
}

// TestMatchSeesThroughSpelling: trailing dots, case, empty labels and
// IPv6 zones do not slip a target past a rule.
func TestMatchSeesThroughSpelling(t *testing.T) {
	r, err := New([]string{"test.ru"}, []string{"127.0.0.0/8", "2a02:6b8::/32"})
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{
		"test.ru.": "test.ru", "test.ru..": "test.ru", "A.TEST.RU...": "test.ru", "a..test.ru": "test.ru",
		"127.0.0.1.": "127.0.0.0/8", "2a02:6b8::1%eth0": "2a02:6b8::/32", "test.ru.evil..": "",
	} {
		if got, _ := r.Match(frame.Address{Host: host, Port: 443}); got != want {
			t.Errorf("%q: rule %q want %q", host, got, want)
		}
	}
}

func TestNestedNetworksMatchTheWidest(t *testing.T) {
	r, err := New(nil, []string{"10.1.0.0/16", "192.0.2.0/24", "10.0.0.0/8", "10.200.0.0/16", "2a02:6b8::/32", "2a02::/16"})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"10.1.2.3": "10.0.0.0/8", "10.255.255.255": "10.0.0.0/8", "10.200.0.1": "10.0.0.0/8",
		"192.0.2.9": "192.0.2.0/24", "2a02:6b8::1": "2a02::/16",
		"9.255.255.255": "", "11.0.0.0": "", "192.0.3.0": "", "2a03::1": "", "::ffff:10.0.0.1": "10.0.0.0/8",
	}
	for addr, want := range cases {
		if got, _ := r.MatchAddr(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: rule %q want %q", addr, got, want)
		}
	}
}

func BenchmarkMatchAddrRuPreset(b *testing.B) {
	r, err := New(nil, []string{"preset:ru"})
	if err != nil {
		b.Fatal(err)
	}
	for _, addr := range []string{"87.240.128.1", "94.130.74.148", "2a02:6b8::1", "2001:4860:4860::8888"} {
		a := netip.MustParseAddr(addr)
		b.Run(addr, func(b *testing.B) {
			for b.Loop() {
				r.MatchAddr(a)
			}
		})
	}
}

func TestRuPresetNetworks(t *testing.T) {
	r, err := New(nil, []string{"preset:ru"})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		"77.88.0.0": true, "77.88.63.255": true, // Yandex 77.88.0.0/18
		"87.240.128.0": true, "87.240.191.255": true, // VK 87.240.128.0/18
		"2a02:6b8::1": true, // Yandex 2a02:6b8::/29
		"8.8.8.8":     false, "1.1.1.1": false,
		"94.130.74.148":        false, // Hetzner
		"2001:4860:4860::8888": false,
	}
	for addr, want := range cases {
		if _, got := r.MatchAddr(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: got %v want %v", addr, got, want)
		}
	}
}

func TestPresetInNetworkList(t *testing.T) {
	saved := Presets["ru"]
	t.Cleanup(func() { Presets["ru"] = saved })
	Presets["ru"] = Preset{Domains: saved.Domains, CIDRs: []string{"192.0.2.0/24"}}

	r, err := New(nil, []string{"preset:ru"})
	if err != nil {
		t.Fatal(err)
	}
	if !matches(r, frame.Address{Host: "192.0.2.7"}) {
		t.Error("preset network not matched")
	}
	if matches(r, frame.Address{Host: "yandex.ru"}) {
		t.Error("preset in a network list brought in its domains")
	}
	if _, err := New(nil, []string{"preset:nope"}); err == nil {
		t.Error("unknown preset accepted in a network list")
	}
}

func TestIsKnownPreset(t *testing.T) {
	for entry, want := range map[string]bool{
		"preset:ru":   true,
		" PRESET:RU ": true,
		"preset:mars": false,
		"preset:":     false,
		"ru":          false,
		"10.0.0.0/8":  false,
	} {
		if got := IsKnownPreset(entry); got != want {
			t.Errorf("IsKnownPreset(%q) = %v, want %v", entry, got, want)
		}
	}
}

func TestRUPresetCoversIPCheckServices(t *testing.T) {
	have := map[string]bool{}
	for _, d := range Presets["ru"].Domains {
		have[d] = true
	}
	for _, d := range []string{"ipify.org", "2ip.io", "whoer.net", "ipinfo.io"} {
		if !have[d] {
			t.Errorf("preset:ru lacks IP-check service %s", d)
		}
	}
	for _, d := range []string{"bgp.he.net", "httpbin.org"} {
		if have[d] {
			t.Errorf("preset:ru routes general tool %s direct", d)
		}
	}
}
