package backup

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
)

// postgresURL is a fresh PostgreSQL schema, or skips the test without a
// test server.
func postgresURL(t *testing.T) string {
	t.Helper()
	if !pgtest.Enabled() {
		t.Skip("restoring into PostgreSQL needs " + pgtest.EnvURL)
	}
	return pgtest.URL(t)
}

// A snapshot restores into an empty PostgreSQL schema. Into one that holds
// a panel it restores only with Force, keeping the replaced data as a
// snapshot that restores in turn; the key goes beside it as on SQLite.
func TestRestoreIntoPostgres(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	live := openStore(t, filepath.Join(dir, "panel.db"))
	addUser(t, live, "alice")
	snap := filepath.Join(dir, "snap.tar.gz")
	if _, err := Create(ctx, live, snap, Options{Key: []byte("snapshot key")}); err != nil {
		t.Fatal(err)
	}
	url := postgresURL(t)
	opts := RestoreOptions{From: snap, DB: url, SecretPath: filepath.Join(dir, "etc", "panel.key"), KnownSchema: store.SchemaVersion()}

	res, err := Restore(ctx, opts)
	if err != nil || res.Backup != "" || !res.KeyWritten {
		t.Fatalf("restore into an empty schema = %+v, %v", res, err)
	}
	pg := openStore(t, url)
	if got := countUsers(t, pg); got != 1 {
		t.Fatalf("restored panel has %d users, want 1", got)
	}
	addUser(t, pg, "bob")

	if _, err := Restore(ctx, opts); !errors.Is(err, ErrDBExists) {
		t.Fatalf("restore over a panel without force = %v, want ErrDBExists", err)
	}
	opts.Force = true
	if res, err = Restore(ctx, opts); err != nil {
		t.Fatal(err)
	}
	if got := countUsers(t, pg); got != 1 {
		t.Errorf("after the forced restore: %d users, want 1", got)
	}
	if filepath.Dir(res.Backup) != filepath.Dir(opts.SecretPath) {
		t.Errorf("the replaced data went to %s, want beside the key", res.Backup)
	}
	back := filepath.Join(dir, "back", "panel.db")
	if _, err := Restore(ctx, RestoreOptions{From: res.Backup, DB: back, KnownSchema: store.SchemaVersion()}); err != nil {
		t.Fatalf("restore the kept data: %v", err)
	}
	if got := countUsers(t, openStore(t, back)); got != 2 {
		t.Errorf("the kept data has %d users, want 2", got)
	}
}

// While a panel replica leads on the database, a restore into it is
// refused and changes nothing.
func TestRestoreIntoPostgresWaitsForTheReplicas(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	live := openStore(t, filepath.Join(dir, "panel.db"))
	snap := filepath.Join(dir, "snap.tar.gz")
	if _, err := Create(ctx, live, snap, Options{}); err != nil {
		t.Fatal(err)
	}
	url := postgresURL(t)
	tmp := t.TempDir() // where the restore stages the snapshot
	for _, v := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(v, tmp)
	}
	replica := openStore(t, url)
	release, err := replica.LockOut(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	addUser(t, replica, "bob")

	opts := RestoreOptions{From: snap, DB: url, KnownSchema: store.SchemaVersion(), Force: true}
	if _, err := Restore(ctx, opts); !errors.Is(err, ErrInUse) {
		t.Fatalf("restore under a leading replica = %v, want ErrInUse", err)
	}
	if got := countUsers(t, replica); got != 1 {
		t.Errorf("the refused restore left %d users, want 1", got)
	}
	if left, _ := filepath.Glob(filepath.Join(tmp, "veil-restore-*")); len(left) != 0 {
		t.Errorf("staging left behind: %v", left)
	}
}
