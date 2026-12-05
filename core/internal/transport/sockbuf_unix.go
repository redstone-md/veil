// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build darwin || linux

package transport

import "golang.org/x/sys/unix"

// socketBuffer reads one SOL_SOCKET buffer size; 0 when it cannot.
func socketBuffer(fd, opt int) int {
	size, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, opt)
	if err != nil {
		return 0
	}
	return size
}
