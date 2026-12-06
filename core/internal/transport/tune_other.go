// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build !darwin && !linux

package transport

func tuneServerConn(uintptr) {}

// CongestionControl: this OS has no per-socket choice to report.
func CongestionControl() (name string, preferred bool) { return "", false }
