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
	`|\[?(?i:[0-9a-f]{0,4}:){2,7}(?i:[0-9a-f]{0,4})(?:\.\d{1,3}){0,3}(?:%[\w.-]{1,16})?\]?(?::\d{1,5})?` +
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

// maxAddressLen bounds an address match: the longest IPv6 form, with an
// IPv4 tail, a zone, brackets and a port, fits. A longer match is redacted
// unparsed, and each match is parsed a bounded number of times.
const maxAddressLen = 80

// redactAddress redacts m when it is an IP address, alone or with a port,
// that names a host. A match may run into the colon before an address and
// the colons and full stops after it, so a leading colon is dropped when
// the rest is an address, and trailing ones one at a time until what is
// left parses; both stay beside the redaction. The wildcard and loopback
// addresses a node binds name no host and stay readable; a match that is
// no address, such as a time of day, stays as it is.
func redactAddress(m string) string {
	if len(m) > maxAddressLen {
		return redacted
	}
	if r := redactTrailing(m); r != m || !strings.HasPrefix(m, ":") {
		return r
	}
	return ":" + redactTrailing(m[1:])
}

// redactTrailing is redactAddress for a match that starts where an address
// would.
func redactTrailing(m string) string {
	for s := m; s != ""; s = s[:len(s)-1] {
		if addr, ok := parseAddress(s); ok {
			if addr.IsUnspecified() || addr.IsLoopback() {
				return m
			}
			return redacted + m[len(s):]
		}
		if last := s[len(s)-1]; last != ':' && last != '.' {
			break
		}
	}
	return m
}

// parseAddress parses s as an IP address, bracketed or not, with an
// optional port, unmapping an IPv4-mapped IPv6 address.
func parseAddress(s string) (netip.Addr, bool) {
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	addr, err := netip.ParseAddr(strings.Trim(s, "[]"))
	return addr.Unmap(), err == nil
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
