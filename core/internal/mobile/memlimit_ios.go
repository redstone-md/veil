// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build ios

package mobile

import "runtime/debug"

// goMemoryLimit is the soft limit on Go's memory in the iOS packet
// tunnel extension. iOS kills the extension at a footprint of about
// 50 MB, of which the host and system libraries hold some 6 MB. Left
// to GOGC alone the heap may reach twice its live data before a
// collection, which at speed-test rates carried it past the kill line;
// near this limit the collector runs sooner instead.
const goMemoryLimit = 28 << 20

// limitProcessMemory applies goMemoryLimit.
func limitProcessMemory() { debug.SetMemoryLimit(goMemoryLimit) }
