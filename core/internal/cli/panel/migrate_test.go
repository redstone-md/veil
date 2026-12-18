package panel

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// migrate-db refuses a source database a running panel holds open, before
// it connects to the target.
func TestMigrateDBRefusesARunningPanel(t *testing.T) {
	db := filepath.Join(t.TempDir(), "panel.db")
	s, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = Command().Run(context.Background(), []string{"panel", "migrate-db",
		"--from", db, "--to", "postgres://veil@127.0.0.1:1/unreachable?connect_timeout=1"})
	if err == nil || !strings.Contains(err.Error(), "stop the panel") {
		t.Fatalf("migrate-db from a running panel: %v; want it told to stop the panel", err)
	}
}
