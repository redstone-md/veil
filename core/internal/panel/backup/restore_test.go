package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

// Restore replaces the database's contents, not its file, under the lock
// it holds throughout: a panel that opened the file in the meantime would
// otherwise keep writing to the copy set aside.
func TestRestoreKeepsTheDatabaseFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "panel.db")
	live := openStore(t, path)
	addUser(t, live, "alice")
	snap := filepath.Join(dir, "snap.tar.gz")
	if _, err := Create(ctx, live, snap, Options{}); err != nil {
		t.Fatal(err)
	}
	addUser(t, live, "bob")
	_ = live.Close()
	before := identity(t, path)

	res, err := Restore(ctx, RestoreOptions{From: snap, DB: path, KnownSchema: store.SchemaVersion(), Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, identity(t, path)) {
		t.Error("the restore moved another file into the database's place")
	}
	if got := countUsers(t, openStore(t, path)); got != 1 {
		t.Errorf("restored panel has %d users, want 1", got)
	}
	if got := countUsers(t, openStore(t, res.Backup)); got != 2 {
		t.Errorf("the kept database has %d users, want 2", got)
	}
}

// identity stats path through an open handle, which on Windows reads the
// file's ID at once rather than from the path when compared.
func identity(t *testing.T, path string) os.FileInfo {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// A snapshot that cannot be copied in after the key was written puts the
// old key back and leaves the database and no copy of it behind.
func TestFailedCopyPutsTheKeyBack(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path, keyPath := filepath.Join(dir, "panel.db"), filepath.Join(dir, "panel.key")
	live := openStore(t, path)
	addUser(t, live, "alice")
	_ = live.Close()
	if err := os.WriteFile(keyPath, []byte("old key"), 0o600); err != nil {
		t.Fatal(err)
	}
	stagedKey, err := stageKey(keyPath, []byte("new key"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := sqlitedb.OpenExclusive(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	o := RestoreOptions{DB: path, SecretPath: keyPath, Force: true}
	_, err = replaceLocked(ctx, db, o, dir, stagedKey, ".x.bak") // a directory is no snapshot
	_ = db.Close()
	if err == nil {
		t.Fatal("copying a directory in succeeded")
	}
	if got, err := os.ReadFile(keyPath); err != nil || string(got) != "old key" {
		t.Errorf("key after the failure = %q, %v; want the old one", got, err)
	}
	if _, err := os.Stat(path + ".x.bak"); !os.IsNotExist(err) {
		t.Errorf("a copy of the database was left behind: %v", err)
	}
	if got := countUsers(t, openStore(t, path)); got != 1 {
		t.Errorf("the database has %d users after the failure, want 1", got)
	}
}
