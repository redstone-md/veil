// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

// Session log and failure text behind veil_set_log_path,
// veil_log_message, veil_log_snapshot and veil_last_error. One journal per process: the
// path is set before any handle exists, a failed veil_create has no
// handle, and tun2socks logs process-wide.

package main

import "C"

import (
	"errors"
	"log/slog"
	"sync/atomic"

	"github.com/redstone-md/veil/core/internal/applog"
	"github.com/redstone-md/veil/core/internal/diag"
)

// journalBytes bounds the in-memory journal.
const journalBytes = 256 << 10

var (
	journal = applog.New(journalBytes)
	// logger is every handle's logger; VEIL_LOG_LEVEL overrides info.
	logger = journal.Logger(diag.LogLevelFromEnv(slog.LevelInfo))
)

var (
	errBadHandle = errors.New("bad handle")
	errRunning   = errors.New("session already running")
)

var lastErr atomic.Pointer[string]

// setLastError makes err, without the addresses it names
// (applog.ErrorText), the text of veil_last_error, and returns it.
func setLastError(err error) string {
	text := applog.ErrorText(err)
	lastErr.Store(&text)
	return text
}

func clearLastError() { lastErr.Store(nil) }

// lastError is the text behind veil_last_error.
func lastError() string {
	if p := lastErr.Load(); p != nil {
		return *p
	}
	return ""
}

// fail records err as the last error, logs it under stage and
// returns rc, for the exports that report failure as a code.
func fail(rc C.int, stage string, err error) C.int {
	setLastError(err)
	logger.Error("libveil: "+stage+" failed", "err", err)
	return rc
}
