package nodectl

import (
	"net"
	"net/netip"
	"regexp"
	"strings"

	"github.com/redstone-md/veil/core/internal/applog"
)

// Bounds of the logs command's answer.
const (
	DefaultLogLines = 200
	MaxLogLines     = 2000
	MaxLogBytes     = 64 << 10
)

// JournalBytes is the size of the in-memory log ring a node keeps for the
// logs command, a few times MaxLogBytes.
const JournalBytes = 256 << 10

// logSecret matches what the panel must not receive from a node's log on
// top of what the journal already redacts (share links and the secrets it
// was given): join tokens, the values of credentials (any key ending in
// secret, token or password) and of destinations and peers, and candidate
// IP addresses, with or without a port, which redactAddress checks.
var logSecret = regexp.MustCompile(`vjt1\.[A-Za-z0-9_\-.=]+` +
	`|(?i:[\w.-]*(?:secret|token|password)|\b(?:peer|remote|target|dst))=(?:"(?:[^"\\]|\\.)*"|\S+)` +
	`|\[?(?i:[0-9a-f]{0,4}:){2,7}(?i:[0-9a-f]{0,4})(?:\.\d{1,3}){0,3}\]?(?::\d{1,5})?` +
	`|\b\d{1,3}(?:\.\d{1,3}){3}\b(?::\d{1,5})?`)

const redacted = "<redacted>"

// redact replaces one logSecret match.
func redact(m string) string {
	if strings.HasPrefix(m, "vjt1.") {
		return redacted
	}
	if key, _, ok := strings.Cut(m, "="); ok {
		return key + "=" + redacted
	}
	return redactAddress(m)
}

// redactAddress redacts m when it is an IP address, alone or with a port,
// that names a host. The wildcard and loopback addresses a node binds name
// none and stay readable; a match that is no address, such as a time of day,
// stays as it is.
func redactAddress(m string) string {
	host := m
	if h, _, err := net.SplitHostPort(m); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return m
	}
	if addr = addr.Unmap(); addr.IsUnspecified() || addr.IsLoopback() {
		return m
	}
	return redacted
}

// Tail returns the newest lines of j's log, at most lines (DefaultLogLines
// when 0, capped at MaxLogLines) and MaxLogBytes, redacted.
func Tail(j *applog.Journal, lines int) string {
	if lines <= 0 {
		lines = DefaultLogLines
	}
	lines = min(lines, MaxLogLines)
	all := strings.SplitAfter(j.Snapshot(), "\n")
	if n := len(all); n > 0 && all[n-1] == "" {
		all = all[:n-1]
	}
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	text := logSecret.ReplaceAllStringFunc(strings.Join(all, ""), redact)
	if len(text) > MaxLogBytes {
		text = text[len(text)-MaxLogBytes:]
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		}
	}
	return text
}
