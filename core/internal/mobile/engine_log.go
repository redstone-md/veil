// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"context"
	"log/slog"
	"net/netip"
	"regexp"
	"strings"

	t2slog "github.com/xjasonlyu/tun2socks/v2/log"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// useEngineLogger sends tun2socks's process-wide log to logger:
// warnings and up, with every IP address masked, since tun2socks names
// the destination of the flow it warns about.
func useEngineLogger(logger *slog.Logger) {
	t2slog.SetLogger(zap.New(slogCore{logger: logger}))
}

// slogCore is a zapcore.Core that forwards entries to a slog.Logger.
type slogCore struct {
	logger *slog.Logger
}

func (slogCore) Enabled(l zapcore.Level) bool { return l >= zapcore.WarnLevel }

// With drops fields: tun2socks formats everything into the message.
func (c slogCore) With([]zapcore.Field) zapcore.Core { return c }

func (c slogCore) Check(e zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(e.Level) {
		return ce.AddCore(e, c)
	}
	return ce
}

func (c slogCore) Write(e zapcore.Entry, _ []zapcore.Field) error {
	level := slog.LevelWarn
	if e.Level >= zapcore.ErrorLevel {
		level = slog.LevelError
	}
	c.logger.Log(context.Background(), level, "tun2socks: "+maskAddrs(e.Message))
	return nil
}

func (slogCore) Sync() error { return nil }

// addrCandidate matches runs that may spell an IP address, with or
// without port and brackets; maskAddrs keeps the runs that do not
// parse as one.
var addrCandidate = regexp.MustCompile(`[\[\]0-9A-Fa-f:.]{3,}`)

// maskAddrs replaces every IP address (and its port) in s.
func maskAddrs(s string) string {
	return addrCandidate.ReplaceAllStringFunc(s, func(run string) string {
		trimmed := strings.TrimSuffix(run, ":")
		if _, err := netip.ParseAddrPort(trimmed); err == nil {
			return "<addr>" + run[len(trimmed):]
		}
		if _, err := netip.ParseAddr(strings.Trim(trimmed, "[]")); err == nil {
			return "<addr>" + run[len(trimmed):]
		}
		return run
	})
}
