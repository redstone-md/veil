// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build !darwin

package transport

import "syscall"

// SizesSocketBuffers: this OS autotunes TCP buffers well enough.
const SizesSocketBuffers = false

// dialControl tunes the socket and leaves its buffers to the OS.
func dialControl(_, _ string, c syscall.RawConn) error { return c.Control(tuneConn) }
