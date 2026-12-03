// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

// Route-set entry points. Platforms that steer traffic with OS routes
// (iOS excludedRoutes, Android excludeRoute, or Android before 13,
// which can only add routes) ask the core for the networks to send
// direct and for the rest of the address space, so the network list
// and the arithmetic live only in Go. Neither call needs a handle:
// Android builds its routes before the session starts.

package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"net/netip"
	"strings"

	"github.com/redstone-md/veil/core/internal/route"
)

// routeFunc is route.Networks or route.Complement.
type routeFunc func(entries []string, f route.Family) ([]netip.Prefix, error)

// routeText runs compute over newline-separated entries and returns
// the resulting CIDRs one per line, without a trailing newline.
func routeText(compute routeFunc, entries string, family int) (string, error) {
	prefixes, err := compute(strings.Split(entries, "\n"), route.Family(family))
	if err != nil {
		return "", err
	}
	lines := make([]string, len(prefixes))
	for i, p := range prefixes {
		lines[i] = p.String()
	}
	return strings.Join(lines, "\n"), nil
}

// routeCString is routeText across the C ABI: NULL on bad input,
// otherwise a string the caller frees with veil_free_string.
func routeCString(compute routeFunc, entries *C.char, family C.int) *C.char {
	text, err := routeText(compute, C.GoString(entries), int(family))
	if err != nil {
		return nil
	}
	return C.CString(text)
}

// veil_route_networks — the networks of one family that the entries
// cover, to send direct. See veil.h for the format.
//
//export veil_route_networks
func veil_route_networks(entries *C.char, family C.int) *C.char {
	return routeCString(route.Networks, entries, family)
}

// veil_route_complement — the networks of one family that the entries
// do not cover, to route into the tunnel. See veil.h for the format.
//
//export veil_route_complement
func veil_route_complement(entries *C.char, family C.int) *C.char {
	return routeCString(route.Complement, entries, family)
}
