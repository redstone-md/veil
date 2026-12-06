// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build !darwin && !linux

package transport

// tuneConn: this OS has neither option.
func tuneConn(uintptr) {}

// CongestionControl: this OS has no per-socket choice to report.
func CongestionControl() (name string, preferred bool) { return "", false }
