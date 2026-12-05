// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build !darwin

package transport

import "syscall"

// SizesSocketBuffers: this OS autotunes TCP buffers well enough.
const SizesSocketBuffers = false

// dialControl leaves the socket as the OS made it.
var dialControl func(network, address string, c syscall.RawConn) error
