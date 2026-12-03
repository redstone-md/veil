// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import (
	"testing"

	"github.com/redstone-md/veil/core/internal/route"
)

func TestRouteText(t *testing.T) {
	cases := []struct {
		name    string
		compute routeFunc
		entries string
		family  int
		want    string
	}{
		{"networks merge, one per line", route.Networks, "10.0.0.0/9\r\n10.128.0.0/9\n\n192.0.2.7\n2001:db8::/32\n", 4, "10.0.0.0/8\n192.0.2.7/32"},
		{"no networks of the family", route.Networks, "10.0.0.0/8", 6, ""},
		{"complement of nothing", route.Complement, "", 6, "::/0"},
		{"complement", route.Complement, "128.0.0.0/1", 4, "0.0.0.0/1"},
	}
	for _, c := range cases {
		got, err := routeText(c.compute, c.entries, c.family)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	if _, err := routeText(route.Networks, "preset:nope", 4); err == nil {
		t.Error("unknown preset accepted")
	}
	if _, err := routeText(route.Complement, "10.0.0.0/8", 0); err == nil {
		t.Error("unknown family accepted")
	}
}
