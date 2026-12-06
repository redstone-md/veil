// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

import "golang.org/x/sys/unix"

// tuneConn sets notSentLowat; darwin offers no choice of congestion
// control per socket.
func tuneConn(fd uintptr) {
	_ = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_NOTSENT_LOWAT, notSentLowat)
}

// CongestionControl: darwin has no per-socket choice to report.
func CongestionControl() (name string, preferred bool) { return "", false }
