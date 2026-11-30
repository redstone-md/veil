// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package relay

import "io"

func readPooled(c io.Reader) ([]byte, int, error) { return readBlocking(c) }
