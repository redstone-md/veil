// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build darwin

package mobile

import (
	"fmt"
	"net"
	"os"

	"github.com/xjasonlyu/tun2socks/v2/core/device"
	"golang.org/x/sys/unix"
	wgtun "golang.zx2c4.com/wireguard/tun"

	"github.com/redstone-md/veil/core/internal/outbound"
)

// openTUNDuplicates: the device openTUN returns works on its own copy
// of fd, so a failed attach closes it.
const openTUNDuplicates = true

// openTUN opens the utun socket of a packet tunnel the way WireGuard
// for iOS does (wgTurnOn): on a non-blocking duplicate, so the
// system's fd stays its own and Close wakes a parked read. wireguard-go
// adds and strips utun's address family header. It gets MTU 0, which
// leaves the interface's MTU alone: the tunnel settings set it.
func openTUN(fd int) (device.Device, error) {
	dup, err := unix.Dup(fd)
	if err != nil {
		return nil, fmt.Errorf("dup: %w", err)
	}
	if err := unix.SetNonblock(dup, true); err != nil {
		_ = unix.Close(dup)
		return nil, fmt.Errorf("set nonblock: %w", err)
	}
	// CreateTUNFromFile closes the file when it fails.
	tun, err := wgtun.CreateTUNFromFile(os.NewFile(uintptr(dup), "/dev/tun"), 0)
	if err != nil {
		return nil, err
	}
	dev, err := newWGDevice(tun, utunHeader)
	if err != nil {
		_ = tun.Close()
		return nil, err
	}
	return dev, nil
}

// DefaultDirectDial is the direct dial of a TUN session whose host set
// none: a plain socket, since the system keeps the packet tunnel
// provider's own sockets out of its tunnel.
func DefaultDirectDial() outbound.DialFunc {
	return (&net.Dialer{}).DialContext
}
