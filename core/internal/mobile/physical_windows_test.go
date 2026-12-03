// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build windows

package mobile

import (
	"errors"
	"net"
	"testing"

	"golang.org/x/sys/windows"
)

// physicalIPv4 returns the interface the dialer should pick, skipping
// the test on a machine without an IPv4 default route.
func physicalIPv4(t *testing.T) uint32 {
	t.Helper()
	index, err := defaultRouteInterface(windows.AF_INET, 0)
	if errors.Is(err, errNoPhysicalRoute) {
		t.Skip("no IPv4 default route")
	}
	if err != nil {
		t.Fatal(err)
	}
	return index
}

func TestPhysicalDialerBindsToTheDefaultRouteInterface(t *testing.T) {
	index := physicalIPv4(t)
	// Connecting a UDP socket sends nothing but picks its source
	// address, which shows the interface the socket is bound to.
	c, err := new(PhysicalDialer).DialContext(t.Context(), "udp", "192.0.2.1:9")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	iface, err := net.InterfaceByIndex(int(index))
	if err != nil {
		t.Fatal(err)
	}
	addrs, err := iface.Addrs()
	if err != nil {
		t.Fatal(err)
	}
	local := c.LocalAddr().(*net.UDPAddr).IP
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(local) {
			return
		}
	}
	t.Fatalf("source %v is not on interface %d (%s): %v", local, index, iface.Name, addrs)
}

func TestPhysicalDialerSkipsTheTunnelInterface(t *testing.T) {
	index := physicalIPv4(t)
	row := windows.MibIpInterfaceRow{Family: windows.AF_INET, InterfaceIndex: index}
	if err := windows.GetIpInterfaceEntry(&row); err != nil {
		t.Fatal(err)
	}
	// Pretend the physical interface is the tunnel: it must not be
	// picked again.
	got, err := defaultRouteInterface(windows.AF_INET, row.InterfaceLuid)
	if err == nil && got == index {
		t.Fatalf("picked the skipped interface %d", index)
	}
}
