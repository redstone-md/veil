package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/pgdb"
	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

// Migrating a panel from before workspaces puts its users, groups and
// audit entries in the default workspace, and its admins keep their roles.
func TestMigrationMovesDataIntoDefault(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.URL(t)
	var (
		raw *sql.DB
		err error
	)
	if dsn == "" {
		dsn = filepath.Join(t.TempDir(), "panel.db")
		raw, err = sqlitedb.Open(dsn, migrations[:12])
	} else {
		raw, err = pgdb.Open(ctx, dsn, pgMigrations[:1])
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO admins(username, password_hash, created_at, role) VALUES ('root', 'x', 1, 'owner')`,
		`INSERT INTO users(id, name, pubkey_b64, privkey_sealed, created_at, status, revision) VALUES ('u1', 'alice', 'pk', 'k', 1, 'active', 1)`,
		`INSERT INTO audit_log(at, actor, ip, action) VALUES (1, 'root', '', 'user.create')`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()
	s, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if u, err := s.GetUser(ctx, AllWorkspaces(), "u1"); err != nil || u.Workspace != DefaultWorkspace {
		t.Errorf("user after migration: %+v, %v", u, err)
	}
	groups, err := s.ListGroups(ctx, InWorkspaces(DefaultWorkspace))
	if err != nil || len(groups) != 1 || groups[0].Name != "Default" {
		t.Errorf("default workspace groups = %+v, %v", groups, err)
	}
	if a, err := s.GetAdmin(ctx, "root"); err != nil || a.Role != authz.RoleOwner || len(a.Grants) != 0 {
		t.Errorf("admin after migration: %+v, %v", a, err)
	}
	if n, err := s.CountWorkspaces(ctx); err != nil || n != 1 {
		t.Errorf("workspaces = %d, %v; want the default one", n, err)
	}
	// The old entry concerned the panel: only an unscoped reader sees it.
	if got, _ := s.ListAudit(ctx, AuditFilter{Scope: InWorkspaces(DefaultWorkspace)}); len(got) != 0 {
		t.Errorf("default workspace audit = %+v; want none", got)
	}
}

func mustWorkspace(t *testing.T, s *Store, name string, q WorkspaceQuota) (Workspace, Group) {
	t.Helper()
	ctx := context.Background()
	w, err := s.CreateWorkspace(ctx, name, q, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.CreateGroup(ctx, name+" nodes", w.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return w, g
}

func TestWorkspaceQuotas(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	w, g := mustWorkspace(t, s, "acme", WorkspaceQuota{MaxUsers: ptr(2), MaxDeviceLimit: ptr(2), MaxGroups: ptr(1)})
	add := func(name string, limit *int) (User, error) {
		return s.CreateUser(ctx, User{Name: name, PubkeyB64: "pk-" + name, PrivkeySealed: []byte("k"), Workspace: w.ID, DeviceLimit: limit})
	}
	a, err := add("a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.Groups[0] != g.ID || a.DeviceLimit != nil {
		t.Fatalf("first user %+v; want the workspace group, following the panel default", a)
	}
	if _, err := add("b", ptr(0)); !errors.Is(err, ErrQuotaDevices) {
		t.Errorf("unlimited devices under a cap: %v", err)
	}
	b, err := add("b", ptr(2))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := add("c", nil); !errors.Is(err, ErrQuotaUsers) {
		t.Errorf("third user: %v; want ErrQuotaUsers", err)
	}
	if _, err := s.UpdateUser(ctx, AllWorkspaces(), a.ID, time.Now(), func(u *User) error { u.DeviceLimit = ptr(5); return nil }); !errors.Is(err, ErrQuotaDevices) {
		t.Errorf("raise past the cap: %v", err)
	}
	if _, err := s.CreateGroup(ctx, "second", w.ID, time.Now()); !errors.Is(err, ErrQuotaGroups) {
		t.Errorf("second group: %v; want ErrQuotaGroups", err)
	}
	other := defaultGroup(t, s)
	if _, err := s.UpdateUser(ctx, AllWorkspaces(), a.ID, time.Now(), func(u *User) error { u.Groups = []string{other}; return nil }); !errors.Is(err, ErrGroupWorkspace) {
		t.Errorf("join another workspace's group: %v", err)
	}
	// Lowering the cap brings the explicit limits above it down, at a new
	// revision; a user following the default keeps following it.
	w, err = s.UpdateWorkspace(ctx, w.ID, time.Now(), func(w *Workspace) { w.Quota.MaxDeviceLimit = ptr(1) })
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUser(ctx, AllWorkspaces(), b.ID); *got.DeviceLimit != 1 || got.Revision <= b.Revision {
		t.Errorf("after lowering the cap: limit %d, revision %d (was %d)", *got.DeviceLimit, got.Revision, b.Revision)
	}
	if got, _ := s.GetUser(ctx, AllWorkspaces(), a.ID); got.DeviceLimit != nil {
		t.Errorf("after lowering the cap: limit %d, want the panel default", *got.DeviceLimit)
	}
	if w.Usage.Users != 2 || w.Usage.Groups != 1 {
		t.Errorf("usage %+v", w.Usage)
	}
}

// A user who follows the panel default keeps following it under a device
// cap and gets the smaller of the two, whatever the default becomes; only
// explicit limits are bounded on write, and a rename touches nobody.
func TestDeviceCapHoldsTheDefault(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	w, _ := mustWorkspace(t, s, "acme", WorkspaceQuota{MaxDeviceLimit: ptr(5)})
	u, err := s.CreateUser(ctx, User{Name: "a", PubkeyB64: "pk-a", PrivkeySealed: []byte("k"), Workspace: w.ID})
	if err != nil {
		t.Fatal(err)
	}
	setDefault := func(limit int) {
		t.Helper()
		d, err := s.GetDefaults(ctx)
		if err != nil {
			t.Fatal(err)
		}
		d.DeviceLimit = limit
		if err := s.SetDefaults(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	effective := func() int {
		t.Helper()
		got, err := s.GetUser(ctx, AllWorkspaces(), u.ID)
		if err != nil {
			t.Fatal(err)
		}
		d, err := s.GetDefaults(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got.DeviceLimit != nil {
			t.Fatalf("limit %d stored; want the user to follow the default", *got.DeviceLimit)
		}
		return EffectiveLimit(got, d)
	}
	if got := effective(); got != 3 {
		t.Errorf("default 3 under cap 5: %d", got)
	}
	setDefault(10)
	if got := effective(); got != 5 {
		t.Errorf("default 10 under cap 5: %d", got)
	}
	setDefault(0)
	if got := effective(); got != 5 {
		t.Errorf("unlimited default under cap 5: %d", got)
	}

	// The node enforces the capped default when a device arrives.
	var seen []panelsync.DeviceSeen
	for _, id := range []string{"d1", "d2", "d3", "d4", "d5", "d6"} {
		seen = append(seen, panelsync.DeviceSeen{UserID: u.ID, ID: id, Name: id})
	}
	rejected, err := s.RecordDevices(ctx, "node-a", seen, time.Now())
	if want := []panelsync.DeviceRef{{UserID: u.ID, ID: "d6"}}; err != nil || !slices.Equal(rejected, want) {
		t.Errorf("rejected %v, %v; want %v", rejected, err, want)
	}

	before, err := s.GetUser(ctx, AllWorkspaces(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateWorkspace(ctx, w.ID, time.Now(), func(w *Workspace) { w.Name = "acme 2" }); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUser(ctx, AllWorkspaces(), u.ID); got.Revision != before.Revision {
		t.Errorf("a rename moved the user to revision %d from %d", got.Revision, before.Revision)
	}
	// A cap change reaches the nodes: the user's effective limit moved.
	if _, err := s.UpdateWorkspace(ctx, w.ID, time.Now(), func(w *Workspace) { w.Quota.MaxDeviceLimit = ptr(4) }); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUser(ctx, AllWorkspaces(), u.ID); got.Revision <= before.Revision {
		t.Errorf("lowering the cap left the user at revision %d", got.Revision)
	}
	if got := effective(); got != 4 {
		t.Errorf("unlimited default under cap 4: %d", got)
	}

	// Going back to the default is allowed under a cap, as creating is.
	if _, err := s.UpdateUser(ctx, AllWorkspaces(), u.ID, time.Now(), func(u *User) error { u.DeviceLimit = ptr(2); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateUser(ctx, AllWorkspaces(), u.ID, time.Now(), func(u *User) error { u.DeviceLimit = nil; return nil }); err != nil {
		t.Errorf("back to the panel default under a cap: %v", err)
	}
}

// The traffic quota counts the month's bytes of the workspace's users,
// removed ones included, and stops new users once reached.
func TestWorkspaceTrafficQuota(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	w, _ := mustWorkspace(t, s, "acme", WorkspaceQuota{MaxTrafficBytes: ptr(int64(1000))})
	u, err := s.CreateUser(ctx, User{Name: "a", PubkeyB64: "pk-a", PrivkeySealed: []byte("k"), Workspace: w.ID})
	if err != nil {
		t.Fatal(err)
	}
	n := mustJoin(t, s)
	if _, err := s.RecordPoll(ctx, n.ID, panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 1500}}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, AllWorkspaces(), u.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetWorkspace(ctx, w.ID, time.Now()); err != nil || got.Usage.TrafficBytes != 1500 {
		t.Errorf("workspace traffic = %+v, %v; want 1500", got.Usage, err)
	}
	if _, err := s.CreateUser(ctx, User{Name: "b", PubkeyB64: "pk-b", PrivkeySealed: []byte("k"), Workspace: w.ID}); !errors.Is(err, ErrQuotaTraffic) {
		t.Errorf("new user past the traffic quota: %v", err)
	}
	if _, err := s.CreateUser(ctx, User{Name: "c", PubkeyB64: "pk-c", PrivkeySealed: []byte("k")}); err != nil {
		t.Errorf("the default workspace has no quota: %v", err)
	}
}

func TestScopedLists(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	w, _ := mustWorkspace(t, s, "acme", WorkspaceQuota{})
	mustUser(t, s, "panel-user", nil)
	if _, err := s.CreateUser(ctx, User{Name: "acme-user", PubkeyB64: "pk-x", PrivkeySealed: []byte("k"), Workspace: w.ID}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		sc   Scope
		want int
	}{{AllWorkspaces(), 2}, {InWorkspaces(w.ID), 1}, {Scope{}, 0}} {
		if got, err := s.ListUsers(ctx, c.sc); err != nil || len(got) != c.want {
			t.Errorf("ListUsers(%+v) = %d users, %v; want %d", c.sc, len(got), err, c.want)
		}
	}
	if got, _ := s.ListGroups(ctx, InWorkspaces(w.ID)); len(got) != 1 || got[0].Workspace != w.ID {
		t.Errorf("acme groups = %+v", got)
	}
	if err := s.DeleteWorkspace(ctx, w.ID); !errors.Is(err, ErrWorkspaceNotEmpty) {
		t.Errorf("delete a workspace with users: %v", err)
	}
	if err := s.DeleteWorkspace(ctx, DefaultWorkspace); !errors.Is(err, ErrDefaultWorkspace) {
		t.Errorf("delete the default workspace: %v", err)
	}
}

func TestAdminGrants(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	w, _ := mustWorkspace(t, s, "acme", WorkspaceQuota{})
	if err := s.CreateAdmin(ctx, "both", "password1", authz.RoleViewer, WorkspaceGrant{w.ID, authz.RoleAdmin}); !errors.Is(err, ErrBadGrant) {
		t.Errorf("panel role and grant: %v", err)
	}
	if err := s.CreateAdmin(ctx, "owner", "password1", "", WorkspaceGrant{w.ID, authz.RoleOwner}); !errors.Is(err, ErrBadGrant) {
		t.Errorf("owner in a workspace: %v", err)
	}
	if err := s.CreateAdmin(ctx, "res", "password1", "", WorkspaceGrant{w.ID, authz.RoleOperator}); err != nil {
		t.Fatal(err)
	}
	a, err := s.UpdateAdmin(ctx, "res", PasswordlessGuard{}, func(a *Admin) { a.Grants[0].Role = authz.RoleViewer })
	if err != nil || len(a.Grants) != 1 || a.Grants[0].Role != authz.RoleViewer {
		t.Fatalf("update grant: %+v, %v", a, err)
	}
	if got, err := s.AdminGrants(ctx, "res"); err != nil || len(got) != 1 || got[0] != (WorkspaceGrant{w.ID, authz.RoleViewer}) {
		t.Errorf("stored grants = %+v, %v", got, err)
	}
}
