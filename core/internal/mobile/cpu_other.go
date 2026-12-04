// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build !unix

package mobile

import "time"

// processCPU is unknown where the TUN fd pipe does not run.
func processCPU() (time.Duration, bool) { return 0, false }
