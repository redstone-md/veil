// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build darwin

package transport

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// SizesSocketBuffers: darwin (iOS included) keeps TCP buffers far
// below what a fast path needs; Linux, Android and Windows autotune
// to several MB on their own and are left alone.
const SizesSocketBuffers = true

// dialControl sizes both buffers of a socket before it connects and
// tunes it. The connection goes ahead even if the kernel refuses every
// size; the caller sees the result in PathStats.RecvBuf and SendBuf.
func dialControl(_, _ string, c syscall.RawConn) error {
	return c.Control(func(fd uintptr) {
		for _, opt := range []int{unix.SO_RCVBUF, unix.SO_SNDBUF} {
			sizeBuffer(func(size int) error {
				return unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, opt, size)
			})
		}
		tuneConn(fd)
	})
}
