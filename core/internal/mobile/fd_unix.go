// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build unix

package mobile

import "golang.org/x/sys/unix"

// checkOpenFD fails unless fd is an open descriptor. tun2socks checks
// the fd it is given on Linux only; elsewhere a stale number would
// pass and the netstack would read from nothing.
func checkOpenFD(fd int) error {
	_, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
	return err
}
