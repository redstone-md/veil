// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package applog

import (
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSnapshotHoldsLoggedRecords(t *testing.T) {
	j := New(1 << 10)
	log := j.Logger(slog.LevelInfo)
	log.Info("transport connected", "transport", "quic")
	log.Debug("below the level")

	snap := j.Snapshot()
	if !strings.Contains(snap, "transport connected") || !strings.Contains(snap, "transport=quic") {
		t.Fatalf("snapshot misses the record:\n%s", snap)
	}
	if strings.Contains(snap, "below the level") {
		t.Fatalf("snapshot holds a record below the level:\n%s", snap)
	}
}

func TestRingKeepsNewestLinesWithinLimit(t *testing.T) {
	j := New(16)
	for _, line := range []string{"aaaaaa\n", "bbbbbb\n", "cccccc\n"} {
		if _, err := j.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if got := j.Snapshot(); got != "bbbbbb\ncccccc\n" {
		t.Fatalf("snapshot = %q", got)
	}
}

// Each process opens the file anew: the iOS extension restarts with
// every connection, and the previous run is what the user exports.
func TestFileKeepsPreviousSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "veil.log")
	for _, msg := range []string{"first session", "second session"} {
		j := New(1 << 10)
		if err := j.SetPath(path); err != nil {
			t.Fatal(err)
		}
		j.Logger(slog.LevelInfo).Info(msg)
		if err := j.SetPath(""); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	first := strings.Index(string(raw), "first session")
	second := strings.Index(string(raw), "second session")
	if first < 0 || second < first {
		t.Fatalf("file lost a session:\n%s", raw)
	}
}

func TestFullFileMovesAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "veil.log")
	full := strings.Repeat("x", maxFileBytes)
	if err := os.WriteFile(path, []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	j := New(1 << 10)
	if err := j.SetPath(path); err != nil {
		t.Fatal(err)
	}
	j.Logger(slog.LevelInfo).Info("fresh")
	if err := j.SetPath(""); err != nil {
		t.Fatal(err)
	}
	if old, _ := os.ReadFile(path + ".1"); string(old) != full {
		t.Fatalf("previous file not kept as .1 (%d bytes)", len(old))
	}
	if cur, _ := os.ReadFile(path); strings.Contains(string(cur), "xxx") || !strings.Contains(string(cur), "fresh") {
		t.Fatalf("current file = %.80q", cur)
	}
}

// A tunnel can run for days on one SetPath: the file moves aside as
// soon as it reaches the cap, not only at the next open.
func TestFileRotatesWhileWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "veil.log")
	seed := strings.Repeat("x", maxFileBytes-10)
	if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	j := New(1 << 10)
	if err := j.SetPath(path); err != nil {
		t.Fatal(err)
	}
	log := j.Logger(slog.LevelInfo)
	log.Info("fills the file")
	log.Info("starts the next one")
	if err := j.SetPath(""); err != nil {
		t.Fatal(err)
	}
	old, _ := os.ReadFile(path + ".1")
	if !strings.HasPrefix(string(old), seed) || !strings.Contains(string(old), "fills the file") {
		t.Fatalf(".1 = %d bytes, want the full file", len(old))
	}
	if cur, _ := os.ReadFile(path); strings.Contains(string(cur), "xxx") || !strings.Contains(string(cur), "starts the next one") {
		t.Fatalf("current file = %.80q", cur)
	}
}

// A file that stops taking lines says so once in the ring, which the
// host still exports, rather than on every line or not at all.
func TestFileFailureIsNotedOnce(t *testing.T) {
	j := New(1 << 10)
	if err := j.SetPath(filepath.Join(t.TempDir(), "veil.log")); err != nil {
		t.Fatal(err)
	}
	_ = j.file.Close() // the file goes away under the journal
	// SetPath("") releases the crash output's copy of the file.
	t.Cleanup(func() { _ = j.SetPath("") })
	log := j.Logger(slog.LevelInfo)
	log.Info("first")
	log.Info("second")
	snap := j.Snapshot()
	if n := strings.Count(snap, "session log file failed"); n != 1 {
		t.Fatalf("failure noted %d times:\n%s", n, snap)
	}
	if !strings.Contains(snap, "second") {
		t.Fatalf("the ring lost a line:\n%s", snap)
	}
}

// TestErrorsLoseTheirDestinations: dial and lookup errors spell the
// address or hostname they failed on; the journal keeps the rest.
func TestErrorsLoseTheirDestinations(t *testing.T) {
	_, dialErr := net.Dial("tcp", "127.0.0.1:1")
	if dialErr == nil {
		t.Skip("something listens on 127.0.0.1:1")
	}
	_, dnsErr := net.Dial("tcp", "veil-journal-test.invalid:443")
	if dnsErr == nil {
		t.Skip("the resolver answered for an .invalid name")
	}
	j := New(1 << 10)
	log := j.Logger(slog.LevelInfo)
	log.Warn("direct dial failed", "err", fmt.Errorf("direct: %w", dialErr))
	log.Warn("direct dial failed", "err", dnsErr)

	snap := j.Snapshot()
	if !strings.Contains(snap, "dial tcp") {
		t.Fatalf("journal lost the error:\n%s", snap)
	}
	for _, leak := range []string{"127.0.0.1:1", "veil-journal-test.invalid"} {
		if strings.Contains(snap, leak) {
			t.Errorf("journal leaks %q:\n%s", leak, snap)
		}
	}
}

func TestJournalRedactsSecretsLinksAndDestinations(t *testing.T) {
	const key = "c2VjcmV0LWtleS1ieXRlcw=="
	const linkBody = "eyJzZXJ2ZXJzIjpbXX0"
	path := filepath.Join(t.TempDir(), "veil.log")
	j := New(1 << 10)
	if err := j.SetPath(path); err != nil {
		t.Fatal(err)
	}
	j.Redact(key)
	log := j.Logger(slog.LevelDebug)
	log.Warn("decode veil://"+linkBody+" failed", "key", key)
	log.Warn("session open stream", "target", "example.com:443", "dst", "203.0.113.7:443")
	if err := j.SetPath(""); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"snapshot": j.Snapshot(), "file": string(file)} {
		if !strings.Contains(out, "session open stream") {
			t.Fatalf("%s lost the record:\n%s", name, out)
		}
		for _, leak := range []string{key, linkBody, "example.com", "203.0.113.7"} {
			if strings.Contains(out, leak) {
				t.Errorf("%s leaks %q:\n%s", name, leak, out)
			}
		}
	}
}

// crashLogEnv names the log file a re-run of this test binary logs to
// before it panics.
const crashLogEnv = "VEIL_APPLOG_CRASH_LOG"

// crashMessage is what the re-run panics with: a destination and a
// share link, which the log must never hold.
const crashMessage = "dial example.com:443 via 203.0.113.7:443 failed for veil://eyJzZXJ2ZXJzIjpbXX0"

// TestCrashLandsInTheNextRunsLog: a process that dies of a Go panic
// leaves the panic and its traceback for the next run, which adds them
// to the log after the last line, with destinations and share links
// redacted as in any other line.
func TestCrashLandsInTheNextRunsLog(t *testing.T) {
	if path := os.Getenv(crashLogEnv); path != "" {
		j := New(1 << 10)
		if err := j.SetPath(path); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		j.Logger(slog.LevelInfo).Info("last line before the crash")
		panic(crashMessage)
	}

	path := filepath.Join(t.TempDir(), "veil.log")
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashLandsInTheNextRunsLog$")
	cmd.Env = append(os.Environ(), crashLogEnv+"="+path)
	if err := cmd.Run(); err == nil {
		t.Fatal("the crashing process exited cleanly")
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "panic:") {
		t.Fatalf("the raw crash went straight into the exported log:\n%s", data)
	}

	j := New(1 << 10)
	if err := j.SetPath(path); err != nil {
		t.Fatal(err)
	}
	if err := j.SetPath(""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	last := strings.Index(got, "last line before the crash")
	crash := strings.Index(got, "panic: dial")
	if last < 0 || crash < last || !strings.Contains(got[crash:], "goroutine ") {
		t.Fatalf("the log misses the crash after the last line:\n%s", got)
	}
	for _, leak := range []string{"example.com", "203.0.113.7", "eyJzZXJ2ZXJzIjpbXX0"} {
		if strings.Contains(got, leak) {
			t.Errorf("the log leaks %q:\n%s", leak, got)
		}
	}
	if !strings.Contains(got, "applog_test.go") {
		t.Errorf("the traceback lost its code locations:\n%s", got)
	}
	if _, err := os.Stat(path + crashSuffix); !os.IsNotExist(err) {
		if info, _ := os.Stat(path + crashSuffix); info != nil && info.Size() > 0 {
			t.Errorf("the crash file still holds the raw crash")
		}
	}
}

// TestCrashReportIsRecordedOnceAndBounded: a report that fills the log
// past its cap, or is larger than the cap itself (a runtime fatal
// error dumps every goroutine), is recorded once, cut to a bound, and
// never stops SetPath from returning.
func TestCrashReportIsRecordedOnceAndBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "veil.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", maxFileBytes-100)), 0o600); err != nil {
		t.Fatal(err)
	}
	report := "panic: boom\n\ngoroutine 1 [running]:\n" + strings.Repeat("main.f()\n\t/src/main.go:1 +0x1\n", maxFileBytes/16)
	if err := os.WriteFile(path+crashSuffix, []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	j := New(1 << 10)
	done := make(chan error, 1)
	go func() { done <- j.SetPath(path) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SetPath never returned")
	}
	if err := j.SetPath(""); err != nil {
		t.Fatal(err)
	}
	cur, _ := os.ReadFile(path)
	old, _ := os.ReadFile(path + ".1")
	all := string(old) + string(cur)
	if n := strings.Count(all, "panic: boom"); n != 1 {
		t.Fatalf("report recorded %d times", n)
	}
	if len(cur) > 2*maxCrashBytes {
		t.Fatalf("report took %d bytes, want it cut near %d", len(cur), maxCrashBytes)
	}
}

// TestCrashTraceKeepsOnlyCode: the traceback keeps function names and
// file:line but not the argument words, which can hold an address
// passed by value; long base64 runs in the message, which may be a
// key, go too.
func TestCrashTraceKeepsOnlyCode(t *testing.T) {
	const key = "c2VjcmV0LWtleS1ieXRlcy1sb25nLWVub3VnaC10by1jb3VudA=="
	report := "panic: bad key " + key + "\n\ngoroutine 7 [running]:\n" +
		"net/netip.Addr.String({{0xffff, 0xcb007107}, 0xc000012345})\n\t/go/src/net/netip/netip.go:812 +0x1d\n" +
		"created by main.start in goroutine 1\n\t/src/main.go:9 +0x2a\n"
	got := crashText(report)
	for _, leak := range []string{key, "0xcb007107", "0xc000012345"} {
		if strings.Contains(got, leak) {
			t.Errorf("crash text keeps %q:\n%s", leak, got)
		}
	}
	for _, keep := range []string{"net/netip.Addr.String(...)", "netip.go:812", "created by main.start in goroutine 1", "goroutine 7 [running]:"} {
		if !strings.Contains(got, keep) {
			t.Errorf("crash text lost %q:\n%s", keep, got)
		}
	}
}

// TestCutCrashKeepsNoArguments: cutting a long report never leaves a
// frame whose argument words escaped redaction.
func TestCutCrashKeepsNoArguments(t *testing.T) {
	frame := "net/netip.Addr.String({{0xffff, 0xcb007107}, 0xc000012345})\n\t/go/src/net/netip/netip.go:812 +0x1d\n"
	for pad := range 40 {
		report := "panic: boom" + strings.Repeat(" ", pad) + "\n\ngoroutine 1 [running]:\n" + strings.Repeat(frame, maxCrashBytes/len(frame)+2)
		if got := crashText(report); strings.Contains(got, "0xcb007107") || len(got) > maxCrashBytes+32 {
			t.Fatalf("pad %d: cut report leaks arguments or overruns (%d bytes)", pad, len(got))
		}
	}
}
