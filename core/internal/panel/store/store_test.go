package store

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestOpenCreatesMissingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "veil")
	s, err := Open(filepath.Join(dir, "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 {
		t.Errorf("directory mode %v, want 0700", fi.Mode().Perm())
	}
}

// The database holds sealed user keys and the admin password hash. It is
// owner-only however the umask is set and whoever created the file, and so
// are the -wal and -shm files SQLite creates with the database's mode.
func TestOpenRestrictsDatabaseFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are POSIX")
	}
	path := filepath.Join(t.TempDir(), "panel.db")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mustUser(t, s, "a", nil) // writes, so the WAL files exist
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v, want 0600", filepath.Base(p), fi.Mode().Perm())
		}
	}
}

func mustUser(t *testing.T, s *Store, name string, quota *int64) User {
	t.Helper()
	u, err := s.CreateUser(context.Background(), User{
		Name: name, PubkeyB64: "pk-" + name, PrivkeySealed: []byte("sealed-" + name), Quota: quota,
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func mustJoin(t *testing.T, s *Store) Node {
	t.Helper()
	ctx := context.Background()
	secret, err := s.CreateJoinToken(ctx, "n1", defaultGroup(t, s), time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	n, _, err := s.RedeemJoinToken(ctx, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// defaultGroup is the group new users and nodes join unless told otherwise.
func defaultGroup(t *testing.T, s *Store) string {
	t.Helper()
	d, err := s.GetDefaults(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return d.GroupID
}

func ids(us []User) []string {
	var out []string
	for _, u := range us {
		out = append(out, u.ID)
	}
	return out
}

func TestChangesSinceRevision(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	a := mustUser(t, s, "a", nil)
	b := mustUser(t, s, "b", nil)
	mark := b.Revision // revision right after creating b
	if _, err := s.UpdateUser(ctx, b.ID, time.Now(), func(u *User) error { u.Status = users.StatusRevoked; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, a.ID); err != nil {
		t.Fatal(err)
	}

	got, deleted, rev, err := s.Changes(ctx, 0, defaultGroup(t, s))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids(got), []string{b.ID}) || len(deleted) != 0 || rev != 4 {
		t.Fatalf("Changes(0) = %v, %v, rev %d", ids(got), deleted, rev)
	}
	if got[0].Status != users.StatusRevoked || got[0].Revision != 3 {
		t.Fatalf("updated user = %+v", got[0])
	}

	got, deleted, rev, err = s.Changes(ctx, mark, defaultGroup(t, s))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids(got), []string{b.ID}) || !slices.Equal(deleted, []string{a.ID}) || rev != 4 {
		t.Fatalf("Changes(%d) = %v, %v, rev %d", mark, ids(got), deleted, rev)
	}

	got, deleted, _, err = s.Changes(ctx, rev, defaultGroup(t, s))
	if err != nil || len(got) != 0 || len(deleted) != 0 {
		t.Fatalf("Changes(current) = %v, %v, %v", ids(got), deleted, err)
	}
}

func TestUpdateUserErrorWritesNothing(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "a", nil)
	boom := errors.New("boom")
	if _, err := s.UpdateUser(ctx, u.ID, time.Now(), func(u *User) error { u.Name = "x"; return boom }); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	got, err := s.GetUser(ctx, u.ID)
	if err != nil || got.Name != "a" || got.Revision != u.Revision {
		t.Fatalf("user changed: %+v, %v", got, err)
	}
}

// UpdateUser settles the status it writes against expiry and quota, both
// ways: the operator chooses active or revoked, the store derives the rest.
func TestUpdateUserSettlesStatus(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	q := func(n int64) *int64 { return &n }
	for _, c := range []struct {
		name   string
		start  User
		change func(*User)
		want   users.Status
	}{
		{"raised quota frees an over-quota user", User{Used: 120, Quota: q(100), Status: users.StatusQuotaExceeded},
			func(u *User) { u.Quota = q(200) }, users.StatusActive},
		{"cleared quota frees an over-quota user", User{Used: 120, Quota: q(100), Status: users.StatusQuotaExceeded},
			func(u *User) { u.Quota = nil }, users.StatusActive},
		{"quota raised to exactly used stays over", User{Used: 120, Quota: q(100), Status: users.StatusQuotaExceeded},
			func(u *User) { u.Quota = q(120) }, users.StatusQuotaExceeded},
		{"lowered quota marks an active user", User{Used: 120, Quota: q(200)},
			func(u *User) { u.Quota = q(100) }, users.StatusQuotaExceeded},
		{"un-revoking an expired user lands on expired", User{ExpiresAt: &past, Status: users.StatusRevoked},
			func(u *User) { u.Status = users.StatusActive }, users.StatusExpired},
		{"un-revoking an over-quota user lands on quota_exceeded", User{Used: 120, Quota: q(100), Status: users.StatusRevoked},
			func(u *User) { u.Status = users.StatusActive }, users.StatusQuotaExceeded},
		{"raised quota on an expired over-quota user lands on expired", User{Used: 120, Quota: q(100), ExpiresAt: &past, Status: users.StatusQuotaExceeded},
			func(u *User) { u.Quota = q(200) }, users.StatusExpired},
		{"extended expiry frees an expired user", User{ExpiresAt: &past, Status: users.StatusExpired},
			func(u *User) { u.ExpiresAt = &future }, users.StatusActive},
		{"revoking stays revoked", User{Used: 120, Quota: q(100), ExpiresAt: &past, Status: users.StatusQuotaExceeded},
			func(u *User) { u.Status = users.StatusRevoked }, users.StatusRevoked},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			s := openStore(t)
			start := c.start
			start.Name, start.PubkeyB64, start.PrivkeySealed = "a", "pk-a", []byte("sealed")
			u, err := s.CreateUser(ctx, start)
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.UpdateUser(ctx, u.ID, now, func(u *User) error { c.change(u); return nil })
			if err != nil {
				t.Fatal(err)
			}
			stored, err := s.GetUser(ctx, u.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != c.want || stored.Status != c.want {
				t.Fatalf("status returned %s, stored %s; want %s", got.Status, stored.Status, c.want)
			}
		})
	}
}

func TestDuplicateUser(t *testing.T) {
	s := openStore(t)
	mustUser(t, s, "a", nil)
	_, err := s.CreateUser(context.Background(), User{Name: "a", PubkeyB64: "other", PrivkeySealed: []byte{1}})
	if !errors.Is(err, ErrDuplicateName) {
		t.Fatalf("duplicate name: %v", err)
	}
	_, err = s.CreateUser(context.Background(), User{Name: "b", PubkeyB64: "pk-a", PrivkeySealed: []byte{1}})
	if !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("duplicate key: %v", err)
	}
}

func TestRecordPollCountsEachSeqOnce(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "u", nil)
	n := mustJoin(t, s)
	now := time.Now()

	poll := func(seq, bytes int64) {
		t.Helper()
		_, err := s.RecordPoll(ctx, n.ID, panelsync.PollRequest{Seq: seq, Usage: map[string]int64{u.ID: bytes}}, "1.2.3.4", now)
		if err != nil {
			t.Fatal(err)
		}
	}
	check := func(wantUsed int64) {
		t.Helper()
		got, err := s.GetUser(ctx, u.ID)
		if err != nil || got.Used != wantUsed {
			t.Fatalf("user used = %d, %v; want %d", got.Used, err, wantUsed)
		}
		nodes, err := s.ListNodes(ctx)
		if err != nil || nodes[0].UsedMonth != wantUsed {
			t.Fatalf("node used_month = %d, %v; want %d", nodes[0].UsedMonth, err, wantUsed)
		}
	}
	poll(1, 100)
	poll(1, 100)
	check(100)
	poll(2, 50)
	check(150)

	var perNode int64
	err := s.db.QueryRow(`SELECT SUM(bytes) FROM node_usage WHERE node_id = ? AND month = ?`,
		n.ID, now.UTC().Format("2006-01")).Scan(&perNode)
	if err != nil || perNode != 150 {
		t.Fatalf("node_usage = %d, %v", perNode, err)
	}
}

func TestRecordPollReportsQuotaCrossing(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	quota := int64(120)
	u := mustUser(t, s, "u", &quota)
	free := mustUser(t, s, "free", nil)
	n := mustJoin(t, s)
	now := time.Now()

	poll := func(seq int64, usage map[string]int64) []string {
		t.Helper()
		ex, err := s.RecordPoll(ctx, n.ID, panelsync.PollRequest{Seq: seq, Usage: usage}, "", now)
		if err != nil {
			t.Fatal(err)
		}
		return ex
	}
	if ex := poll(1, map[string]int64{u.ID: 100, free.ID: 1 << 40, "ghost": 5}); len(ex) != 0 {
		t.Fatalf("below quota reported %v", ex)
	}
	if ex := poll(2, map[string]int64{u.ID: 30}); !slices.Equal(ex, []string{u.ID}) {
		t.Fatalf("crossing reported %v", ex)
	}
	if ex := poll(3, map[string]int64{u.ID: 30}); len(ex) != 0 {
		t.Fatalf("already over quota reported again: %v", ex)
	}
}

func TestRecordPollRateAndInfo(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "u", nil)
	n := mustJoin(t, s)
	t0 := time.Now()

	info := panelsync.NodeInfo{Version: "v1", Sessions: 3}
	if _, err := s.RecordPoll(ctx, n.ID, panelsync.PollRequest{Info: info}, "9.9.9.9", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordPoll(ctx, n.ID, panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 1000}, Info: info}, "9.9.9.9", t0.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	nodes, err := s.ListNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := nodes[0]
	if got.RateBps != 100 || got.RemoteAddr != "9.9.9.9" || got.Info == nil || got.Info.Sessions != 3 || got.LastPoll == nil || got.LastSeq != 1 {
		t.Fatalf("node = %+v", got)
	}
	if _, err := s.RecordPoll(ctx, n.ID, panelsync.PollRequest{Info: info}, "9.9.9.9", t0.Add(20*time.Second)); err != nil {
		t.Fatal(err)
	}
	nodes, _ = s.ListNodes(ctx)
	if nodes[0].RateBps != 0 {
		t.Fatalf("idle poll left rate %v", nodes[0].RateBps)
	}
	if _, err := s.RecordPoll(ctx, "nope", panelsync.PollRequest{}, "", t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown node: %v", err)
	}
}

func TestJoinTokenSingleUseAndExpiry(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Now()

	secret, err := s.CreateJoinToken(ctx, "edge-1", defaultGroup(t, s), 24*time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	node, nodeSecret, err := s.RedeemJoinToken(ctx, secret, now)
	if err != nil || node.Name != "edge-1" || node.ID == "" || nodeSecret == "" {
		t.Fatalf("redeem: %+v, %q, %v", node, nodeSecret, err)
	}
	if _, _, err := s.RedeemJoinToken(ctx, secret, now); !errors.Is(err, ErrTokenUsed) {
		t.Fatalf("second redeem: %v", err)
	}

	late, err := s.CreateJoinToken(ctx, "edge-2", defaultGroup(t, s), 24*time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RedeemJoinToken(ctx, late, now.Add(25*time.Hour)); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("expired redeem: %v", err)
	}
	if _, _, err := s.RedeemJoinToken(ctx, "bogus", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown token: %v", err)
	}

	nodes, err := s.ListNodes(ctx)
	if err != nil || len(nodes) != 1 {
		t.Fatalf("nodes after failed redeems = %d, %v", len(nodes), err)
	}
}

// pendingIDs lists the pending join tokens at now as name to ID.
func pendingIDs(t *testing.T, s *Store, now time.Time) map[string]string {
	t.Helper()
	list, err := s.PendingJoinTokens(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, jt := range list {
		ids[jt.Name] = jt.ID
	}
	return ids
}

func TestPendingJoinTokens(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Now()
	if _, err := s.CreateJoinToken(ctx, "fresh", defaultGroup(t, s), 24*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateJoinToken(ctx, "lapsed", defaultGroup(t, s), time.Hour, now); err != nil {
		t.Fatal(err)
	}
	used, err := s.CreateJoinToken(ctx, "joined", defaultGroup(t, s), 24*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RedeemJoinToken(ctx, used, now); err != nil {
		t.Fatal(err)
	}

	later := now.Add(2 * time.Hour)
	list, err := s.PendingJoinTokens(ctx, later)
	if err != nil || len(list) != 1 {
		t.Fatalf("pending = %+v, %v; want only fresh", list, err)
	}
	jt := list[0]
	if jt.Name != "fresh" || !strings.HasPrefix(jt.ID, "join-") || !IsJoinTokenID(jt.ID) {
		t.Fatalf("pending token: %+v", jt)
	}
	if d := jt.ExpiresAt.Sub(now); d < 23*time.Hour || d > 25*time.Hour {
		t.Fatalf("expires in %v, want about 24h", d)
	}
	if IsJoinTokenID(mustJoin(t, s).ID) {
		t.Fatal("a node ID reads as a join token ID")
	}
}

func TestReissueJoinTokenRevokesTheOldSecret(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Now()
	old, err := s.CreateJoinToken(ctx, "waw-1", defaultGroup(t, s), time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	id := pendingIDs(t, s, now)["waw-1"]

	later := now.Add(30 * time.Minute)
	jt, secret, err := s.ReissueJoinToken(ctx, id, 24*time.Hour, later)
	if err != nil || secret == "" || secret == old {
		t.Fatalf("reissue: %+v, %q, %v", jt, secret, err)
	}
	if jt.ID != id || jt.Name != "waw-1" || jt.ExpiresAt.Unix() != later.Add(24*time.Hour).Unix() {
		t.Fatalf("reissued token: %+v", jt)
	}
	if _, _, err := s.RedeemJoinToken(ctx, old, later); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old secret after reissue: %v", err)
	}
	node, _, err := s.RedeemJoinToken(ctx, secret, later)
	if err != nil || node.Name != "waw-1" {
		t.Fatalf("new secret: %+v, %v", node, err)
	}
	if _, _, err := s.ReissueJoinToken(ctx, id, time.Hour, later); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reissue a redeemed token: %v", err)
	}
	if _, _, err := s.ReissueJoinToken(ctx, node.ID, time.Hour, later); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reissue a node ID: %v", err)
	}

	if _, err := s.CreateJoinToken(ctx, "lapsed", defaultGroup(t, s), time.Hour, time.Now()); err != nil {
		t.Fatal(err)
	}
	lapsed := pendingIDs(t, s, now)["lapsed"]
	if _, _, err := s.ReissueJoinToken(ctx, lapsed, time.Hour, now.Add(2*time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reissue an expired token: %v", err)
	}
}

func TestDeleteJoinToken(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	now := time.Now()
	secret, err := s.CreateJoinToken(ctx, "waw-1", defaultGroup(t, s), time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	id := pendingIDs(t, s, now)["waw-1"]
	if err := s.DeleteJoinToken(ctx, id); err != nil {
		t.Fatal(err)
	}
	if ids := pendingIDs(t, s, now); len(ids) != 0 {
		t.Fatalf("pending after delete: %v", ids)
	}
	if _, _, err := s.RedeemJoinToken(ctx, secret, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("redeem a deleted token: %v", err)
	}
	if err := s.DeleteJoinToken(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestAuthNodeRejectsWrongSecret(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	secret, _ := s.CreateJoinToken(ctx, "n", defaultGroup(t, s), time.Hour, time.Now())
	node, nodeSecret, err := s.RedeemJoinToken(ctx, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.AuthNode(ctx, node.ID, nodeSecret)
	if err != nil || got.ID != node.ID {
		t.Fatalf("good secret: %+v, %v", got, err)
	}
	if _, err := s.AuthNode(ctx, node.ID, nodeSecret+"x"); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("wrong secret: %v", err)
	}
	if _, err := s.AuthNode(ctx, "nope", nodeSecret); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("unknown node: %v", err)
	}
	if _, err := s.AuthNode(ctx, node.ID, secret); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("join secret used as node secret: %v", err)
	}
}

func TestSecretsAreStoredHashed(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	secret, _ := s.CreateJoinToken(ctx, "n", defaultGroup(t, s), time.Hour, time.Now())
	_, nodeSecret, err := s.RedeemJoinToken(ctx, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`SELECT COUNT(*) FROM join_tokens WHERE CAST(secret_hash AS TEXT) = ?`, `SELECT COUNT(*) FROM nodes WHERE CAST(secret_hash AS TEXT) = ?`} {
		for _, plain := range []string{secret, nodeSecret} {
			var n int
			if err := s.db.QueryRow(q, plain).Scan(&n); err != nil || n != 0 {
				t.Fatalf("plaintext secret found: %d, %v", n, err)
			}
		}
	}
}

func TestDeleteNodeRemovesUsage(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "u", nil)
	n := mustJoin(t, s)
	if _, err := s.RecordPoll(ctx, n.ID, panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 5}}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteNode(ctx, n.ID); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM node_usage`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("node_usage rows = %d, %v", rows, err)
	}
	if err := s.DeleteNode(ctx, n.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestAdmins(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	if err := s.CreateAdmin(ctx, "root", "pw1"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAdmin(ctx, "root", "pw2"); !errors.Is(err, ErrDuplicateName) {
		t.Fatalf("duplicate admin: %v", err)
	}
	if err := s.VerifyAdmin(ctx, "root", "pw1"); err != nil {
		t.Fatal(err)
	}
	wrongPw := s.VerifyAdmin(ctx, "root", "nope")
	unknown := s.VerifyAdmin(ctx, "ghost", "pw1")
	if !errors.Is(wrongPw, ErrBadCredentials) || wrongPw != unknown {
		t.Fatalf("wrong password %v, unknown user %v; want the same error", wrongPw, unknown)
	}
	if err := s.SetAdminPassword(ctx, "root", "pw3"); err != nil {
		t.Fatal(err)
	}
	if err := s.VerifyAdmin(ctx, "root", "pw3"); err != nil {
		t.Fatal(err)
	}
	if err := s.VerifyAdmin(ctx, "root", "pw1"); err == nil {
		t.Fatal("old password still works")
	}
	if err := s.SetAdminPassword(ctx, "ghost", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("set unknown admin: %v", err)
	}
}

func TestRecordPollMarksQuotaExceededAtomically(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	quota := int64(100)
	u := mustUser(t, s, "u", &quota)
	n := mustJoin(t, s)
	_, _, prev, _ := s.Changes(ctx, 0, defaultGroup(t, s))

	ex, err := s.RecordPoll(ctx, n.ID, panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 100}}, "", time.Now())
	if err != nil || !slices.Equal(ex, []string{u.ID}) {
		t.Fatalf("exceeded = %v, %v", ex, err)
	}
	got, err := s.GetUser(ctx, u.ID)
	if err != nil || got.Status != users.StatusQuotaExceeded || got.Revision <= u.Revision {
		t.Fatalf("user = %+v, %v", got, err)
	}
	changed, _, _, err := s.Changes(ctx, prev, defaultGroup(t, s))
	if err != nil || !slices.Equal(ids(changed), []string{u.ID}) {
		t.Fatalf("Changes(%d) = %v, %v", prev, ids(changed), err)
	}
}

func TestRecordPollReplayStillUpdatesPollInfo(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "u", nil)
	n := mustJoin(t, s)
	t0 := time.Now()
	req := panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 10}, Info: panelsync.NodeInfo{Version: "v1"}}
	if _, err := s.RecordPoll(ctx, n.ID, req, "a", t0); err != nil {
		t.Fatal(err)
	}
	req.Info.Version = "v2"
	if _, err := s.RecordPoll(ctx, n.ID, req, "b", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	nodes, _ := s.ListNodes(ctx)
	got, _ := s.GetUser(ctx, u.ID)
	nd := nodes[0]
	if got.Used != 10 || nd.UsedMonth != 10 || nd.LastSeq != 1 {
		t.Fatalf("replay changed usage: user %d, node %d, seq %d", got.Used, nd.UsedMonth, nd.LastSeq)
	}
	if nd.Info.Version != "v2" || nd.RemoteAddr != "b" || nd.LastPoll.Unix() != t0.Add(time.Minute).Unix() {
		t.Fatalf("replay did not refresh poll data: %+v", nd)
	}
}

func TestRecordPollRejectsNegativeUsage(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "u", nil)
	n := mustJoin(t, s)
	req := panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 10, "x": -1}, Info: panelsync.NodeInfo{Version: "v9"}}
	if _, err := s.RecordPoll(ctx, n.ID, req, "a", time.Now()); !errors.Is(err, ErrBadUsage) {
		t.Fatalf("got %v", err)
	}
	nodes, _ := s.ListNodes(ctx)
	got, _ := s.GetUser(ctx, u.ID)
	if got.Used != 0 || nodes[0].LastSeq != 0 || nodes[0].LastPoll != nil || nodes[0].Info != nil {
		t.Fatalf("bad usage changed state: user %+v node %+v", got, nodes[0])
	}
}

func TestRecordPollSaturatesAtMaxInt64(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	u := mustUser(t, s, "u", nil)
	n := mustJoin(t, s)
	for seq := int64(1); seq <= 2; seq++ {
		req := panelsync.PollRequest{Seq: seq, Usage: map[string]int64{u.ID: math.MaxInt64 - 5}}
		if _, err := s.RecordPoll(ctx, n.ID, req, "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	nodes, _ := s.ListNodes(ctx)
	got, _ := s.GetUser(ctx, u.ID)
	var perNode int64
	if err := s.db.QueryRow(`SELECT bytes FROM node_usage`).Scan(&perNode); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]int64{"user": got.Used, "node": nodes[0].UsedMonth, "node_usage": perNode} {
		if v != math.MaxInt64 {
			t.Fatalf("%s = %d, want MaxInt64", name, v)
		}
	}
}
