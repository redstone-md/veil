// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build !unix

package mobile

// checkOpenFD has nothing to check where TUN fds do not exist; there
// tun2socks refuses every fd itself.
func checkOpenFD(int) error { return nil }
