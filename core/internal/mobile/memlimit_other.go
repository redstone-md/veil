// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build !ios

package mobile

// limitProcessMemory leaves Go's memory unlimited: only the iOS
// extension runs under a tight memory cap (memlimit_ios.go).
func limitProcessMemory() {}
