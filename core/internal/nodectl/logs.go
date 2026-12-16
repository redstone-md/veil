package nodectl

import (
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
// was given): join tokens, the values of credentials, and clients' and
// their destinations' addresses.
var logSecret = regexp.MustCompile(`vjt1\.[A-Za-z0-9_\-.=]+` +
	`|\b((?:peer|target|dst|secret|token|password|node_secret)=)("(?:[^"\\]|\\.)*"|\S+)`)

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
	text := logSecret.ReplaceAllStringFunc(strings.Join(all, ""), func(m string) string {
		if key, _, ok := strings.Cut(m, "="); ok && !strings.HasPrefix(m, "vjt1.") {
			return key + "=<redacted>"
		}
		return "<redacted>"
	})
	if len(text) > MaxLogBytes {
		text = text[len(text)-MaxLogBytes:]
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		}
	}
	return text
}
