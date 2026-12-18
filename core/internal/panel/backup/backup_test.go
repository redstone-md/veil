package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

func openStore(t *testing.T, path string) *store.Store {
	t.Helper()
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func addUser(t testing.TB, s *store.Store, name string) {
	t.Helper()
	if _, err := s.CreateUser(context.Background(), store.User{Name: name, PubkeyB64: "pk-" + name, PrivkeySealed: []byte("sealed")}); err != nil {
		t.Error(err)
	}
}

func countUsers(t *testing.T, s *store.Store) int {
	t.Helper()
	list, err := s.ListUsers(context.Background(), store.AllWorkspaces())
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

// A snapshot taken while users are being created is a valid database that
// holds whole transactions only: as many users as user-group rows.
func TestSnapshotWhileWriting(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	live := openStore(t, filepath.Join(dir, "panel.db"))
	addUser(t, live, "first")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				addUser(t, live, fmt.Sprintf("u%d", i))
			}
		}
	})
	time.Sleep(20 * time.Millisecond)
	out := filepath.Join(dir, "snap.tar.gz")
	m, err := Create(ctx, live, out, Options{})
	close(stop)
	wg.Wait()
	if err != nil {
		t.Fatal(err)
	}
	if m.SchemaVersion != store.SchemaVersion() || m.HasKey {
		t.Fatalf("manifest = %+v", m)
	}

	restored := filepath.Join(dir, "restored", "panel.db")
	if _, err := Restore(ctx, RestoreOptions{From: out, DB: restored, KnownSchema: store.SchemaVersion()}); err != nil {
		t.Fatal(err)
	}
	db, err := sqlitedb.OpenReadOnly(restored)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var users, memberships int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM users), (SELECT COUNT(DISTINCT user_id) FROM user_groups)`).Scan(&users, &memberships); err != nil {
		t.Fatal(err)
	}
	if users == 0 || users != memberships || users > countUsers(t, live) {
		t.Fatalf("snapshot has %d users and %d with groups; live has %d", users, memberships, countUsers(t, live))
	}
}

// Restore puts the snapshot's data back, keeps the replaced database as a
// .bak file, and refuses while a panel holds the database or without
// --force.
func TestRestoreRoundTrip(t *testing.T) {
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

	opts := RestoreOptions{From: snap, DB: path, KnownSchema: store.SchemaVersion(), Force: true}
	if _, err := Restore(ctx, opts); !errors.Is(err, ErrInUse) {
		t.Fatalf("restore under a running panel = %v, want ErrInUse", err)
	}
	_ = live.Close()
	opts.Force = false
	if _, err := Restore(ctx, opts); !errors.Is(err, ErrDBExists) {
		t.Fatalf("restore without force = %v, want ErrDBExists", err)
	}
	opts.Force = true
	res, err := Restore(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := countUsers(t, openStore(t, path)); got != 1 {
		t.Fatalf("restored panel has %d users, want 1", got)
	}
	if got := countUsers(t, openStore(t, res.Backup)); got != 2 {
		t.Fatalf("the kept database has %d users, want 2", got)
	}

	opts.KnownSchema = store.SchemaVersion() - 1
	if _, err := Restore(ctx, opts); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("restore by an older build = %v, want ErrNewerSchema", err)
	}
}

// An encrypted snapshot with the key restores with its passphrase only,
// and writes the key where none is.
func TestEncryptedSnapshotWithKey(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	live := openStore(t, filepath.Join(dir, "panel.db"))
	addUser(t, live, "alice")
	snap := filepath.Join(dir, "snap.tar.gz.age")
	key := []byte("0123456789abcdef0123456789abcdef")
	if _, err := Create(ctx, live, snap, Options{Key: key, Passphrase: "correct horse"}); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(dir, "new", "panel.db")
	secret := filepath.Join(dir, "new", "panel.key")
	opts := RestoreOptions{From: snap, DB: target, SecretPath: secret, KnownSchema: store.SchemaVersion()}
	for pass, want := range map[string]error{"": ErrEncrypted, "wrong": ErrWrongPassphrase} {
		opts.Passphrase = pass
		if _, err := Restore(ctx, opts); !errors.Is(err, want) {
			t.Fatalf("passphrase %q: %v, want %v", pass, err, want)
		}
	}
	opts.Passphrase = "correct horse"
	res, err := Restore(ctx, opts)
	if err != nil || !res.KeyWritten || !res.Manifest.HasKey {
		t.Fatalf("restore = %+v, %v", res, err)
	}
	if got, err := os.ReadFile(secret); err != nil || string(got) != string(key) {
		t.Fatalf("key file = %q, %v", got, err)
	}
	if got := countUsers(t, openStore(t, target)); got != 1 {
		t.Fatalf("restored panel has %d users, want 1", got)
	}
}

// The scheduler keeps the newest snapshots only, and waits out the
// interval between them.
func TestSchedulerKeepsTheNewest(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	live := openStore(t, filepath.Join(dir, "panel.db"))
	if err := live.SetBackupSettings(ctx, store.BackupSettings{Enabled: true, IntervalHours: 1, Keep: 2}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s := &Scheduler{Store: live, Dir: filepath.Join(dir, "backups"), Now: func() time.Time { return now }}
	for range 4 {
		if err := s.tick(ctx); err != nil {
			t.Fatal(err)
		}
		if err := s.tick(ctx); err != nil { // not due again within the hour
			t.Fatal(err)
		}
		now = now.Add(time.Hour)
	}
	files, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Name != "veil-panel-20261201T030000Z.tar.gz" || files[1].Name != "veil-panel-20261201T020000Z.tar.gz" {
		t.Fatalf("snapshots = %+v", files)
	}
}

// A key entry larger than an archive may hold is refused, not restored as
// its first bytes.
func TestOversizedKeyIsRefused(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range []struct {
		name string
		body []byte
	}{
		{manifestName, []byte(`{"format":1}`)},
		{keyName, bytes.Repeat([]byte("k"), maxSmallEntry+1)},
		{dbName, []byte("db")},
	} {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o600, Size: int64(len(e.body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(e.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	_, _, err := readArchive(&buf, filepath.Join(t.TempDir(), "db"), "", func(Manifest) error { return nil })
	if !errors.Is(err, ErrNotSnapshot) {
		t.Fatalf("read = %v, want ErrNotSnapshot", err)
	}
}

// A restore whose key cannot be written leaves the database it would have
// replaced in place.
func TestRestoreWithUnwritableKeyChangesNothing(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a directory the test cannot write to")
	}
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "panel.db")
	live := openStore(t, path)
	addUser(t, live, "alice")
	snap := filepath.Join(dir, "snap.tar.gz.age")
	opts := Options{Key: []byte("0123456789abcdef0123456789abcdef"), Passphrase: "correct horse"}
	if _, err := Create(ctx, live, snap, opts); err != nil {
		t.Fatal(err)
	}
	addUser(t, live, "bob")
	_ = live.Close()

	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	_, err := Restore(ctx, RestoreOptions{
		From: snap, DB: path, SecretPath: filepath.Join(locked, "panel.key"),
		Passphrase: "correct horse", KnownSchema: store.SchemaVersion(), Force: true,
	})
	if err == nil {
		t.Fatal("restore with an unwritable key succeeded")
	}
	if got := countUsers(t, openStore(t, path)); got != 2 {
		t.Fatalf("the panel's database has %d users after the failed restore, want 2", got)
	}
}
