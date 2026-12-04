// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build !darwin && !linux

package transport

// tcpPathStats has no OS query to make here.
func tcpPathStats(int) (PathStats, bool) { return PathStats{}, false }
