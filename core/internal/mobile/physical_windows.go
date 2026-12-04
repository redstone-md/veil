// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build windows

package mobile

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"net"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Socket options from ws2ipdef.h; x/sys/windows does not define them.
const (
	ipUnicastIf   = 31 // IP_UNICAST_IF, at IPPROTO_IP
	ipv6UnicastIf = 31 // IPV6_UNICAST_IF, at IPPROTO_IPV6
)

var errNoPhysicalRoute = errors.New("mobile: no default route outside the tunnel")

// PhysicalDialer opens the direct flows of a Wintun session. The
// adapter's default route outranks the physical one, so a plain socket
// would loop back into the tunnel; this dialer binds each socket to
// the interface holding the best default route other than the
// adapter's (IP_UNICAST_IF), which keeps it on the user's own network
// without any per-network OS route.
//
// The interface is looked up per socket, so a switch of networks
// mid-session is followed; the route table is small because the
// direct networks are never installed as routes.
type PhysicalDialer struct {
	tunnelLUID atomic.Uint64 // the Wintun adapter; 0 until attached
}

// SkipInterface excludes the adapter with LUID luid from the lookup.
func (d *PhysicalDialer) SkipInterface(luid uint64) { d.tunnelLUID.Store(luid) }

// DialContext is an outbound.DialFunc.
func (d *PhysicalDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := net.Dialer{Control: d.bind}
	return dialer.DialContext(ctx, network, address)
}

// bind pins a socket about to connect to the physical interface of its
// family. network is "tcp4", "udp6" and so on.
func (d *PhysicalDialer) bind(network, _ string, rc syscall.RawConn) error {
	family, level, opt := uint16(windows.AF_INET6), windows.IPPROTO_IPV6, ipv6UnicastIf
	if strings.HasSuffix(network, "4") {
		family, level, opt = windows.AF_INET, windows.IPPROTO_IP, ipUnicastIf
	}
	index, err := defaultRouteInterface(family, d.tunnelLUID.Load())
	if err != nil {
		return fmt.Errorf("mobile: bind %s socket: %w", network, err)
	}
	value := int(index)
	if family == windows.AF_INET {
		// IP_UNICAST_IF takes the index in network byte order;
		// IPV6_UNICAST_IF takes it in host order. Windows is
		// little-endian on every architecture it runs on.
		value = int(bits.ReverseBytes32(index))
	}
	var serr error
	if err := rc.Control(func(fd uintptr) {
		serr = windows.SetsockoptInt(windows.Handle(fd), level, opt, value)
	}); err != nil {
		return fmt.Errorf("mobile: bind %s socket: %w", network, err)
	}
	if serr != nil {
		return fmt.Errorf("mobile: bind %s socket to interface %d: %w", network, index, serr)
	}
	return nil
}

// defaultRouteInterface returns the index of the connected interface
// whose default route for family has the lowest metric (route plus
// interface metric, as Windows ranks them), skipping the interface
// with LUID skip.
func defaultRouteInterface(family uint16, skip uint64) (uint32, error) {
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(family, &table); err != nil {
		return 0, fmt.Errorf("mobile: read the route table: %w", err)
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	var best, bestMetric uint32
	found := false
	for _, route := range table.Rows() {
		if route.DestinationPrefix.PrefixLength != 0 || route.InterfaceLuid == skip {
			continue
		}
		iface := windows.MibIpInterfaceRow{Family: family, InterfaceLuid: route.InterfaceLuid}
		if windows.GetIpInterfaceEntry(&iface) != nil || iface.Connected == 0 {
			continue
		}
		if metric := route.Metric + iface.Metric; !found || metric < bestMetric {
			best, bestMetric, found = route.InterfaceIndex, metric, true
		}
	}
	if !found {
		return 0, errNoPhysicalRoute
	}
	return best, nil
}
