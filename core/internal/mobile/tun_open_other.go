// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build !darwin

package mobile

import (
	"strconv"

	"github.com/xjasonlyu/tun2socks/v2/core/device"
	"github.com/xjasonlyu/tun2socks/v2/core/device/fdbased"

	"github.com/redstone-md/veil/core/internal/outbound"
)

// openTUNDuplicates: the device openTUN returns works on fd itself,
// which stays the caller's when the attach fails.
const openTUNDuplicates = false

// openTUN opens Android's TUN fd as a gVisor fdbased device.
func openTUN(fd int) (device.Device, error) {
	return fdbased.Open(strconv.Itoa(fd), MTU, 0)
}

// DefaultDirectDial is the direct dial of a TUN session whose host set
// none (no VpnService.protect): Unprotected, so direct flows take the
// tunnel instead of looping back into the TUN.
func DefaultDirectDial() outbound.DialFunc {
	return Unprotected
}
