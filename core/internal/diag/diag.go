// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package diag hosts opt-in diagnostics shared by the CLI and
// libveil: an in-process pprof server gated by the VEIL_PPROF_ADDR
// environment variable (loopback binds only) and log-level parsing
// for VEIL_LOG_LEVEL. When the variables are unset nothing binds and
// nothing changes.

package diag

import (
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"strings"
	"sync"
	"time"
)

const pprofEnvVar = "VEIL_PPROF_ADDR"

// StartPprofFromEnv binds a pprof HTTP server when VEIL_PPROF_ADDR
// names a loopback host:port. Idempotent.
func StartPprofFromEnv() {
	once.Do(startPprof)
}

var once sync.Once

func startPprof() {
	addr := strings.TrimSpace(os.Getenv(pprofEnvVar))
	if addr == "" {
		return
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		slog.Warn("pprof: VEIL_PPROF_ADDR ignored; expected host:port", "value", addr, "err", err)
		return
	}
	if !isLoopbackHost(host) {
		slog.Warn("pprof: VEIL_PPROF_ADDR rejected; only loopback binds allowed", "host", host)
		return
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	// No /debug/pprof/cmdline: the command line can carry secrets
	// (veil connect --link embeds the private key).
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	// Host check: a web page using DNS rebinding reaches loopback
	// under its own domain name; only IP literals / localhost pass.
	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			h = r.Host
		}
		h = strings.Trim(h, "[]")
		if h != "localhost" && net.ParseIP(h) == nil {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
	srv := &http.Server{
		Addr:              addr,
		Handler:           guarded,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		slog.Info("pprof: listening (loopback only)", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Warn("pprof: server exited", "err", err)
		}
	}()
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1", "[::1]":
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// LogLevelFromEnv parses VEIL_LOG_LEVEL (debug, info, warn, error),
// defaulting to def when unset or unrecognised.
func LogLevelFromEnv(def slog.Level) slog.Level {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("VEIL_LOG_LEVEL"))) {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return def
}
