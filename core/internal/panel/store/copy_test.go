package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panelsync"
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
	if rows["users"] != 1 || rows["nodes"] != 1 || rows["admins"] != 1 || rows["usage_hourly"] != 2 || rows["groups"] != 1 {
		t.Fatalf("copied rows %v", rows)
	}
	if got, err := dst.GetUser(ctx, u.ID); err != nil || got.Used != 4096 || string(got.PrivkeySealed) != "sealed-alice" {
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
