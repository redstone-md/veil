// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package applog is the client's session log: the record a user
// exports from the app when a connection misbehaves. Logs stay on the
// device; nothing here sends them anywhere.
//
// A Journal keeps the most recent lines in a bounded in-memory ring
// and, once the host names a file, appends every line to it as well.
package applog

import (
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// maxFileBytes caps the journal file. SetPath moves a file that has
// reached it to "<path>.1", replacing the one there, and starts anew.
const maxFileBytes = 1 << 20

// Journal is an io.Writer of log lines. Safe for concurrent use.
type Journal struct {
	mu    sync.Mutex
	lines []string
	size  int
	limit int
	file  *os.File

	secrets []string
}

// redacted replaces what the journal must never hold.
const redacted = "<redacted>"

// shareLink matches a veil:// link, which carries the user's private
// key.
var shareLink = regexp.MustCompile(`veil://[^\s"]+`)

// destinationKeys are the attribute keys under which core logs the
// destinations of user traffic.
var destinationKeys = map[string]bool{"target": true, "dst": true}

// New returns a Journal whose ring keeps at most limit bytes of the
// newest lines.
func New(limit int) *Journal {
	return &Journal{limit: limit}
}

// Logger returns a text logger at level that writes to j, with the
// destinations of user traffic redacted.
func (j *Journal) Logger(level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(j, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if destinationKeys[a.Key] {
				a.Value = slog.StringValue(redacted)
			} else if err, ok := a.Value.Any().(error); ok {
				a.Value = slog.StringValue(ErrorText(err))
			}
			return a
		},
	}))
}

// ErrorText is err's text with the addresses, hostnames and URLs its
// dial, lookup and HTTP errors carry redacted: the form of an error
// that the journal keeps and hosts may show or log. Node addresses go
// too; core logs those under their own keys. Text formatted into a
// message rather than wrapped with %w is out of its reach.
func ErrorText(err error) string {
	text := err.Error()
	var walk func(error)
	walk = func(e error) {
		switch e := e.(type) {
		case *net.OpError:
			if e.Addr != nil {
				text = strings.ReplaceAll(text, e.Addr.String(), redacted)
			}
		case *net.DNSError:
			if e.Name != "" {
				text = strings.ReplaceAll(text, e.Name, redacted)
			}
		case *url.Error:
			if e.URL != "" {
				text = strings.ReplaceAll(text, e.URL, redacted)
			}
		}
		switch e := e.(type) {
		case interface{ Unwrap() error }:
			if inner := e.Unwrap(); inner != nil {
				walk(inner)
			}
		case interface{ Unwrap() []error }:
			for _, inner := range e.Unwrap() {
				walk(inner)
			}
		}
	}
	walk(err)
	return text
}

// Redact makes the journal replace secret wherever it appears in a
// line written after this call. Empty secrets are ignored.
func (j *Journal) Redact(secret string) {
	if secret == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !slices.Contains(j.secrets, secret) {
		j.secrets = append(j.secrets, secret)
	}
}

// Write records p, one or more newline-terminated lines.
func (j *Journal) Write(p []byte) (int, error) {
	n := len(p)
	j.mu.Lock()
	defer j.mu.Unlock()
	text := shareLink.ReplaceAllString(string(p), "veil://"+redacted)
	for _, s := range j.secrets {
		text = strings.ReplaceAll(text, s, redacted)
	}
	for line := range strings.Lines(text) {
		j.lines = append(j.lines, line)
		j.size += len(line)
	}
	for j.size > j.limit && len(j.lines) > 0 {
		j.size -= len(j.lines[0])
		j.lines = j.lines[1:]
	}
	if j.file != nil {
		// Unbuffered: a line written here survives a crash of the
		// process right after it.
		_, _ = j.file.WriteString(text)
	}
	return n, nil
}

// SetPath appends every following line to the file at path as well,
// creating it if missing and keeping what earlier runs wrote there.
// An empty path closes the file and stops the file sink.
func (j *Journal) SetPath(path string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.file != nil {
		err := j.file.Close()
		j.file = nil
		if err != nil {
			return err
		}
	}
	if path == "" {
		return nil
	}
	if info, err := os.Stat(path); err == nil && info.Size() >= maxFileBytes {
		if err := os.Rename(path, path+".1"); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	j.file = f
	return nil
}

// Snapshot returns the ring's lines, oldest first.
func (j *Journal) Snapshot() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return strings.Join(j.lines, "")
}
