package serve

import (
	"io"
	"log"
	"log/slog"
	"strings"
	"testing"
)

// main logs through a text handler on stderr; the panel's logs command
// reads the journal, which must get the same lines, from slog and from the
// log package alike, once each.
func TestServerLogReachesJournal(t *testing.T) {
	prev, prevOut, prevFlags := slog.Default(), log.Writer(), log.Flags()
	t.Cleanup(func() {
		slog.SetDefault(prev)
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	})
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))

	keepLogsInJournal()
	slog.Info("journal probe from slog")
	log.Print("journal probe from log")

	got := journal.Snapshot()
	for _, line := range []string{"journal probe from slog", "journal probe from log"} {
		if n := strings.Count(got, line); n != 1 {
			t.Errorf("journal holds %q %d times, want once", line, n)
		}
	}
}
