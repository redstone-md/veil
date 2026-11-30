// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

// Optional in-process pprof server, gated by the VEIL_PPROF_ADDR
// environment variable. Off by default — when the variable is unset
// nothing binds, nothing imports beyond the standard library, no
// HTTP listener exists.
//
// Used for triaging memory bloat in the desktop client. Set
// `VEIL_PPROF_ADDR=127.0.0.1:6060` before launching veil-desktop.exe
// and the loaded libveil DLL will expose the standard
// /debug/pprof/{heap,allocs,goroutine,profile,...} endpoints on that
// address.
//
// Hardening:
//   - Only loopback hosts (127.0.0.1, ::1, localhost) are accepted.
//     A non-loopback bind is silently rejected so the listener can
//     never be exposed beyond the local machine.
//   - The listener uses a fresh http.ServeMux populated only with
//     the pprof handlers, so it cannot accidentally pick up other
//     init-registered handlers from the surrounding process.
//   - No goroutine is spawned when the env var is unset.

package main

import "github.com/redstone-md/veil/core/internal/diag"

func init() { diag.StartPprofFromEnv() }
