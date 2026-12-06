// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

import "golang.org/x/sys/unix"

// preferredCongestion is what tuneConn asks for. BBR paces by the
// path's measured bandwidth, so the one connection carrying a session
// keeps its speed through the light loss of Wi-Fi and mobile links;
// cubic halved its window on each loss and held a 300 Mbit/s line at
// 50.
const preferredCongestion = "bbr"

// tuneConn sets notSentLowat and asks for BBR. Without the tcp_bbr
// module, or where the kernel does not allow it to this process (an
// unprivileged app on a kernel that restricts it), the socket keeps
// the system default.
func tuneConn(fd uintptr) {
	_ = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_NOTSENT_LOWAT, notSentLowat)
	_ = unix.SetsockoptString(int(fd), unix.IPPROTO_TCP, unix.TCP_CONGESTION, preferredCongestion)
}

// CongestionControl reports the algorithm accepted connections get
// and whether it is the preferred one, by tuning a probe socket the
// same way. "" when it cannot tell.
func CongestionControl() (name string, preferred bool) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return "", false
	}
	defer func() { _ = unix.Close(fd) }()
	tuneConn(uintptr(fd))
	name, err = unix.GetsockoptString(fd, unix.IPPROTO_TCP, unix.TCP_CONGESTION)
	if err != nil {
		return "", false
	}
	return name, name == preferredCongestion
}
