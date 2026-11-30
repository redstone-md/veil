// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package route

import (
	"net"
	"testing"

	"github.com/redstone-md/veil/core/internal/frame"
)

func TestDirect(t *testing.T) {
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
		if got := r.Direct(frame.Address{Host: host, Port: 443}); got != want {
			t.Errorf("%s: got %v want %v", host, got, want)
		}
	}
	if !r.Direct(frame.Address{IP: net.ParseIP("10.9.9.9"), Port: 1}) {
		t.Error("IP target in CIDR not direct")
	}
	if r.Direct(frame.Address{IP: net.ParseIP("8.8.8.8"), Port: 1}) {
		t.Error("8.8.8.8 direct")
	}
	if _, err := New([]string{"preset:nope"}, nil); err == nil {
		t.Error("unknown preset accepted")
	}
	var nilRules *Rules
	if nilRules.Direct(frame.Address{Host: "yandex.ru"}) {
		t.Error("nil rules route direct")
	}
}
