// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

import (
	"testing"

	"golang.org/x/sys/unix"
)

// TestConnsGetTheReportedCongestionControl: accepted and dialed
// connections run the algorithm CongestionControl reports, BBR where
// the kernel allows it.
func TestConnsGetTheReportedCongestionControl(t *testing.T) {
	want, preferred := CongestionControl()
	t.Logf("congestion control %q, preferred %v", want, preferred)
	if want == "" {
		t.Skip("the probe socket could not be read")
	}
	for name, conn := range map[string]func(*testing.T, func(uintptr)){"accepted": acceptedConn, "dialed": dialedConn} {
		var got string
		var err error
		conn(t, func(fd uintptr) { got, err = unix.GetsockoptString(int(fd), unix.IPPROTO_TCP, unix.TCP_CONGESTION) })
		if err != nil || got != want {
			t.Fatalf("%s: TCP_CONGESTION = %q (%v), want %q", name, got, err, want)
		}
	}
}
