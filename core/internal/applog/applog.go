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
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
)

// maxFileBytes caps the journal file. A file that has reached it, at
// SetPath or after a write, moves to "<path>.1", replacing the one
// there, and the journal starts it anew.
const maxFileBytes = 1 << 20

// Journal is an io.Writer of log lines. Safe for concurrent use.
type Journal struct {
	mu    sync.Mutex
	lines []string
	size  int
	limit int

	// The file sink: its path, the open file and its size, and whether
	// its failure is already noted in the ring.
	path       string
	file       *os.File
	fileSize   int64
	fileFailed bool
	// crash is "<path>.crash", the process's crash output while the
	// file sink is open.
	crash *os.File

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

// crashSuffix names the file next to the log that takes a fatal
// error's report, raw, until the next run redacts it into the log.
const crashSuffix = ".crash"

// maxCrashBytes bounds how much of a crash report reaches the log: the
// panic and the crashing goroutine come first, and a runtime fatal
// error that dumps every goroutine would otherwise flood it.
const maxCrashBytes = 64 << 10

// crashSecret matches what may name a destination or carry a key in a
// crash message: IPv4 and IPv6 addresses and lowercase hostnames, each
// with an optional port, and long base64 runs. Go type names
// (net.TCPConn) are capitalised and survive.
var crashSecret = regexp.MustCompile(
	`\[?(?:[0-9a-fA-F]{0,4}:){2,7}[0-9a-fA-F]{0,4}\]?(?::\d+)?` +
		`|\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b` +
		`|\b(?:[a-z0-9-]+\.)+[a-z]{2,}(?::\d+)?\b` +
		`|[A-Za-z0-9+/_-]{32,}={0,2}`)

// crashArgs matches a traceback frame's argument words, which can hold
// an address passed by value.
var crashArgs = regexp.MustCompile(`(?m)^(\S.*)\([0-9a-fx{}, .?]*\)$`)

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
	j.record(string(p))
	return n, nil
}

// record adds text, with share links and secrets redacted, to the
// ring and the file. The caller holds j.mu.
func (j *Journal) record(text string) {
	text = shareLink.ReplaceAllString(text, "veil://"+redacted)
	for _, s := range j.secrets {
		text = strings.ReplaceAll(text, s, redacted)
	}
	j.keep(text)
	if j.file != nil {
		j.writeFile(text)
	}
}

// keep adds text's lines to the ring, dropping the oldest past limit.
func (j *Journal) keep(text string) {
	for line := range strings.Lines(text) {
		j.lines = append(j.lines, line)
		j.size += len(line)
	}
	for j.size > j.limit && len(j.lines) > 0 {
		j.size -= len(j.lines[0])
		j.lines = j.lines[1:]
	}
}

// writeFile appends text to the file, moving the file aside once it
// reaches maxFileBytes. Unbuffered: a line written here survives a
// crash of the process right after it.
func (j *Journal) writeFile(text string) {
	n, err := j.file.WriteString(text)
	j.fileSize += int64(n)
	if err == nil && j.fileSize >= maxFileBytes {
		if err = j.closeFile(); err == nil {
			err = j.openFile(j.path)
		}
	}
	if err != nil && !j.fileFailed {
		// Into the ring only: through a logger this would wait on j.mu.
		j.fileFailed = true
		j.keep(fmt.Sprintf("time=%s level=ERROR msg=%q err=%q\n",
			time.Now().Format(time.RFC3339Nano), "applog: session log file failed", err.Error()))
	}
}

// SetPath appends every following line to the file at path as well,
// creating it if missing and keeping what earlier runs wrote there.
// A fatal error of the process (a Go panic or runtime throw, not a
// kill by the OS) writes its report to "<path>.crash"; the next
// SetPath adds that report to the file, redacted, after the last line
// the crashed run logged. An empty path closes the file and stops
// both.
func (j *Journal) SetPath(path string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.file != nil {
		if err := j.closeFile(); err != nil {
			return err
		}
	}
	if path == "" {
		return nil
	}
	return j.openFile(path)
}

// openFile opens the file sink at path for appending, first moving a
// file that has reached maxFileBytes to "<path>.1".
func (j *Journal) openFile(path string) error {
	// Read before the crash output below empties the file, and record
	// only once the sink is whole: recording may rotate the file, which
	// opens it again.
	crashed, _ := os.ReadFile(path + crashSuffix)
	if info, err := os.Stat(path); err == nil && info.Size() >= maxFileBytes {
		if err := os.Rename(path, path+".1"); err != nil {
			return fmt.Errorf("session log: move the full file aside: %w", err)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("session log: open: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("session log: stat: %w", err)
	}
	// The runtime writes a crash report raw, past any redaction, so it
	// goes to a file of its own that no export reads. The runtime keeps
	// its own duplicate of the descriptor.
	crash, err := os.OpenFile(path+crashSuffix, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err == nil {
		if err = debug.SetCrashOutput(crash, debug.CrashOptions{}); err != nil {
			_ = crash.Close()
		}
	}
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("session log: crash output: %w", err)
	}
	j.path, j.file, j.fileSize, j.fileFailed, j.crash = path, f, info.Size(), false, crash
	if len(crashed) > 0 {
		j.record(fmt.Sprintf("time=%s level=ERROR msg=%q\n", time.Now().Format(time.RFC3339Nano),
			"applog: the previous run crashed; its report follows"))
		j.record(crashText(string(crashed)))
	}
	return nil
}

// crashText is a previous run's crash report as the log keeps it: cut
// to maxCrashBytes, destinations and long base64 runs redacted from
// its message, and the traceback reduced to code — function names and
// file:line, without argument words.
func crashText(report string) string {
	msg, trace := report, ""
	if i := strings.Index(report, "\ngoroutine "); i >= 0 {
		msg, trace = report[:i], report[i:]
	}
	// Redact whole lines first, then cut at a line end: a cut line
	// would no longer match what redacts it.
	text := crashSecret.ReplaceAllString(msg, redacted) + crashArgs.ReplaceAllString(trace, "$1(...)")
	if len(text) > maxCrashBytes {
		text = text[:strings.LastIndexByte(text[:maxCrashBytes], '\n')+1] + "[crash report cut]"
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text
}

// closeFile closes the file sink and stops it, crash output included.
func (j *Journal) closeFile() error {
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	if j.crash != nil {
		_ = j.crash.Close()
		j.crash = nil
	}
	err := j.file.Close()
	j.file = nil
	if err != nil {
		return fmt.Errorf("session log: close: %w", err)
	}
	return nil
}

// Snapshot returns the ring's lines, oldest first.
func (j *Journal) Snapshot() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return strings.Join(j.lines, "")
}
