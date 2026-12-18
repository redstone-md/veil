package panel

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
)

// `veil panel backup --encrypt --include-key` and `veil panel restore` move
// a panel and its key to a new host, on SQLite or PostgreSQL.
func TestBackupAndRestoreCommands(t *testing.T) {
	ctx := context.Background()
	t.Setenv(passphraseEnv, "a long enough passphrase")
	old, fresh := t.TempDir(), t.TempDir()
	db, key := filepath.Join(old, "panel.db"), filepath.Join(old, "panel.key")
	s, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAdmin(ctx, "root", "hunter2!", "owner"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if err := os.WriteFile(key, []byte("sealing-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(old, "snap.tar.gz.age")
	run := func(args ...string) error { return Command().Run(ctx, append([]string{"panel"}, args...)) }
	if err := run("backup", "--db", db, "--secret", key, "--out", snap, "--encrypt", "--include-key"); err != nil {
		t.Fatal(err)
	}

	newDB, newKey := filepath.Join(fresh, "panel.db"), filepath.Join(fresh, "panel.key")
	if err := run("restore", "--db", newDB, "--secret", newKey, "--from", snap); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(newKey); err != nil || string(got) != "sealing-key" {
		t.Fatalf("restored key = %q, %v", got, err)
	}
	s, err = store.Open(newDB)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if ok, err := s.HasAdmin(ctx); err != nil || !ok {
		t.Fatalf("restored panel has an admin: %v, %v", ok, err)
	}

	if !pgtest.Enabled() {
		return
	}
	url := pgtest.URL(t)
	if err := run("restore", "--db", url, "--secret", newKey, "--from", snap); err != nil {
		t.Fatalf("restore into PostgreSQL: %v", err)
	}
	pg, err := store.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	if ok, err := pg.HasAdmin(ctx); err != nil || !ok {
		t.Fatalf("restored PostgreSQL panel has an admin: %v, %v", ok, err)
	}
}
