package panel

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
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

// migrate-db refuses a target database a panel replica leads on, and
// copies into it once the replica is gone.
func TestMigrateDBRefusesATargetInUse(t *testing.T) {
	if !pgtest.Enabled() {
		t.Skip(pgtest.EnvURL + " not set")
	}
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "panel.db")
	src, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	to := pgtest.URL(t)
	replica, err := store.Open(to)
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Close()
	release, err := replica.LockOut(ctx)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"panel", "migrate-db", "--from", db, "--to", to}
	if err := Command().Run(ctx, args); err == nil || !strings.Contains(err.Error(), "stop every panel") {
		t.Fatalf("migrate-db into a database a replica leads on: %v; want it told to stop the panels", err)
	}
	release()
	if err := Command().Run(ctx, args); err != nil {
		t.Fatalf("migrate-db once the replica is gone: %v", err)
	}
}
