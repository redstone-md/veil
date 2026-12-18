package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

// Copy moves a SQLite panel into an empty store (PostgreSQL when the test
// server is set) with every row, the secrets still valid and the ID
// counters past the copied rows.
func TestCopyMovesEverything(t *testing.T) {
	ctx := context.Background()
	src, err := Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err := src.CreateAdmin(ctx, "root", "hunter2!", authz.RoleOwner); err != nil {
		t.Fatal(err)
	}
	u := mustUser(t, src, "alice", nil)
	secret, err := src.CreateJoinToken(ctx, "edge", defaultGroup(t, src), time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	node, nodeSecret, err := src.RedeemJoinToken(ctx, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	poll := panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 4096}}
	if _, err := src.RecordPoll(ctx, node.ID, poll, "198.51.100.7", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := src.AddAudit(ctx, AuditEntry{At: time.Now(), Actor: "root", Action: "user.create"}); err != nil {
		t.Fatal(err)
	}

	dst := openStore(t)
	counts, err := Copy(ctx, src, dst)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]int64{}
	for _, c := range counts {
		rows[c.Table] = c.Rows
	}
	if rows["users"] != 1 || rows["nodes"] != 1 || rows["admins"] != 1 || rows["usage_hourly"] != 3 || rows["groups"] != 1 {
		t.Fatalf("copied rows %v", rows)
	}
	if got, err := dst.GetUser(ctx, AllWorkspaces(), u.ID); err != nil || got.Used != 4096 || string(got.PrivkeySealed) != "sealed-alice" {
		t.Fatalf("copied user %+v, %v", got, err)
	}
	if _, err := dst.AuthNode(ctx, node.ID, nodeSecret); err != nil {
		t.Fatalf("node secret after copy: %v", err)
	}
	if _, err := dst.VerifyAdmin(ctx, "root", "hunter2!"); err != nil {
		t.Fatalf("admin password after copy: %v", err)
	}
	if err := dst.AddAudit(ctx, AuditEntry{At: time.Now(), Actor: "root", Action: "admin.login"}); err != nil {
		t.Fatalf("new audit entry after copy: %v", err)
	}
	if _, err := Copy(ctx, src, dst); !errors.Is(err, ErrTargetNotEmpty) {
		t.Fatalf("second copy: %v, want ErrTargetNotEmpty", err)
	}
}

// OpenSource reads a stopped panel's database as it is, without migrating
// or otherwise changing the file, and Copy moves it out. It refuses a
// database at another schema than this build's, and one a running panel
// holds open.
func TestOpenSourceLeavesTheDatabaseAlone(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "panel.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustUser(t, s, "alice", nil)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before := fileSum(t, path)
	src, err := OpenSource(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	counts, err := Copy(ctx, src, openStore(t))
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(counts, func(c TableCount) bool { return c.Table == "users" }); i < 0 || counts[i].Rows != 1 {
		t.Errorf("copied %v; want alice", counts)
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	if fileSum(t, path) != before {
		t.Error("reading the source changed the file")
	}

	for name, schema := range map[string][]string{
		"older": migrations[:len(migrations)-1],
		"newer": append(slices.Clone(migrations), `CREATE TABLE later (x INTEGER)`),
	} {
		other := filepath.Join(dir, name+".db")
		db, err := sqlitedb.Open(other, schema)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenSource(ctx, other); !errors.Is(err, ErrSchemaVersion) {
			t.Errorf("%s schema: %v, want ErrSchemaVersion", name, err)
		}
		db, err = sqlitedb.OpenReadOnly(other)
		if err != nil {
			t.Fatal(err)
		}
		if v, err := sqlitedb.Version(ctx, db); err != nil || v != len(schema) {
			t.Errorf("%s schema left at v%d (%v), want v%d", name, v, err, len(schema))
		}
		_ = db.Close()
	}

	live, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if _, err := OpenSource(ctx, path); !errors.Is(err, sqlitedb.ErrInUse) {
		t.Errorf("a database a panel has open: %v, want sqlitedb.ErrInUse", err)
	}
}

// fileSum is the SHA-256 of the file at path.
func fileSum(t *testing.T, path string) [sha256.Size]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}
