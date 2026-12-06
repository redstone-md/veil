// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

import (
	"net"
	"time"
)

// Socket buffer sizes the outer TCP transports ask for where the OS
// needs telling (see SizesSocketBuffers). iOS autotunes the Network
// Extension's receive buffer to a few hundred KB, and the tunnel's
// throughput followed that window at about window / RTT.
const (
	socketBufferTarget = 4 << 20
	// SocketBufferFloor is the smallest size the dialer settles for;
	// a socket below it on a sizing OS means the kernel refused.
	SocketBufferFloor = 1 << 20
)

// NewDialer returns the dialer for the outer TCP connection of a
// tunnel (Reality, WSS). It tunes the socket as tuneConn says and,
// where SizesSocketBuffers, sets SO_RCVBUF and SO_SNDBUF before
// connect, so the window scale in the SYN covers the larger receive
// window.
func NewDialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{Timeout: timeout, Control: dialControl}
}

// sizeBuffer asks set for socketBufferTarget, halving on refusal down
// to SocketBufferFloor, and returns the size accepted or 0.
func sizeBuffer(set func(size int) error) int {
	for size := socketBufferTarget; size >= SocketBufferFloor; size /= 2 {
		if set(size) == nil {
			return size
		}
	}
	return 0
}
