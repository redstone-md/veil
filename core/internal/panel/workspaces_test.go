package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// tenancy is a panel with two workspaces: the default one and "acme",
// each with a user, a group and a notification channel, and an admin of
// acme signed in as res.
type tenancy struct {
	*apiFixture
	acme                      workspaceView
	acmeGroup, defGroup       string
	acmeUser, defUser         userView
	acmeChannel, panelChannel channelView
	res                       func(*http.Request)
}

func newTenancy(t *testing.T) *tenancy {
	t.Helper()
	f := &tenancy{apiFixture: newAPIFixture(t)}
	f.login(t)
	mustDecode(t, f.call("POST", "/api/workspaces", map[string]any{"name": "acme", "quota": map[string]any{"max_users": 2}}),
		http.StatusCreated, &f.acme)
	var g groupView
	mustDecode(t, f.call("POST", "/api/groups", map[string]any{"name": "acme-de", "workspace": f.acme.ID}), http.StatusCreated, &g)
	f.acmeGroup, f.defGroup = g.ID, defaultGroup(t, f.p.Store)
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "acme-1", "workspace": f.acme.ID}), http.StatusCreated, &f.acmeUser)
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "panel-1"}), http.StatusCreated, &f.defUser)
	hook := map[string]any{"kind": "webhook", "name": "crm", "url": "https://hooks.example.com/veil"}
	mustDecode(t, f.call("POST", "/api/notifications/channels", hook), http.StatusCreated, &f.panelChannel)
	hook["workspace"] = f.acme.ID
	mustDecode(t, f.call("POST", "/api/notifications/channels", hook), http.StatusCreated, &f.acmeChannel)
	if err := f.p.Store.CreateAdmin(context.Background(), "res", "password1", "",
		store.WorkspaceGrant{Workspace: f.acme.ID, Role: authz.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	rec := f.send("POST", "/api/login", map[string]string{"username": "res", "password": "password1"}, func(*http.Request) {})
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			f.res = withCookie(c)
		}
	}
	if f.res == nil {
		t.Fatalf("res signs in: %d", rec.Code)
	}
	return f
}

// ids decodes a JSON list answer and returns each item's "id" or
// "username".
func ids(t *testing.T, rec *http.Response) []string {
	t.Helper()
	var items []map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&items); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range items {
		id, _ := it["id"].(string)
		if id == "" {
			id, _ = it["username"].(string)
		}
		out = append(out, id)
	}
	return out
}

func (f *tenancy) list(t *testing.T, path string, auth func(*http.Request)) []string {
	t.Helper()
	rec := f.send("GET", path, nil, auth)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d", path, rec.Code)
	}
	return ids(t, rec.Result())
}

// A workspace admin lists only their workspace's users, groups, nodes,
// channels and admins, and every route naming another workspace's object
// answers 404 as if it did not exist.
func TestWorkspaceAdminIsIsolated(t *testing.T) {
	f := newTenancy(t)
	f.addNodeIn(t, "shared", f.defGroup, realityNode())
	n := f.addNodeIn(t, "acme-node", f.acmeGroup, realityNode())
	for path, want := range map[string]string{
		"/api/users":                  f.acmeUser.ID,
		"/api/groups":                 f.acmeGroup,
		"/api/nodes":                  n.ID,
		"/api/notifications/channels": f.acmeChannel.ID,
		"/api/admins":                 "res",
		"/api/workspaces":             f.acme.ID,
	} {
		if got := f.list(t, path, f.res); len(got) != 1 || got[0] != want {
			t.Errorf("%s = %v; want only %s", path, got, want)
		}
	}
	u, g, c := f.defUser.ID, f.defGroup, f.panelChannel.ID
	for _, r := range []struct{ method, path string }{
		{"PATCH", "/api/users/" + u}, {"DELETE", "/api/users/" + u}, {"GET", "/api/users/" + u + "/link"},
		{"GET", "/api/users/" + u + "/devices"}, {"POST", "/api/users/" + u + "/reset-key"},
		{"POST", "/api/users/" + u + "/reset-usage"}, {"GET", "/api/usage?scope=user&id=" + u},
		{"PATCH", "/api/groups/" + g}, {"DELETE", "/api/groups/" + g},
		{"PATCH", "/api/notifications/channels/" + c}, {"DELETE", "/api/notifications/channels/" + c},
		{"GET", "/api/notifications/channels/" + c + "/attempts"},
		{"PATCH", "/api/admins/root"}, {"DELETE", "/api/admins/root"},
	} {
		if rec := f.send(r.method, r.path, map[string]any{"name": "x"}, f.res); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d, want 404", r.method, r.path, rec.Code)
		}
	}
	for _, r := range []struct{ method, path string }{
		{"POST", "/api/workspaces"}, {"PUT", "/api/defaults"}, {"GET", "/api/node-profiles"},
		{"PATCH", "/api/nodes/" + n.ID}, {"PUT", "/api/notifications/settings"},
	} {
		if rec := f.send(r.method, r.path, map[string]any{}, f.res); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d, want 403", r.method, r.path, rec.Code)
		}
	}
	// The panel's notification thresholds, which their channels fire at,
	// they read but do not change.
	if rec := f.send("GET", "/api/notifications/settings", nil, f.res); rec.Code != http.StatusOK {
		t.Errorf("read notification thresholds: %d", rec.Code)
	}
	// Their own objects work as usual.
	if rec := f.send("PATCH", "/api/users/"+f.acmeUser.ID, map[string]any{"note": "vip"}, f.res); rec.Code != http.StatusOK {
		t.Errorf("edit own user: %d", rec.Code)
	}
}

// The audit log a workspace admin reads holds their workspace's entries
// only, and a token they make sees what they see.
func TestWorkspaceAuditAndTokens(t *testing.T) {
	f := newTenancy(t)
	var entries struct {
		Items []auditView `json:"items"`
	}
	mustDecode(t, f.send("GET", "/api/audit", nil, f.res), http.StatusOK, &entries)
	if len(entries.Items) == 0 {
		t.Fatal("no audit entries for acme")
	}
	for _, e := range entries.Items {
		if e.Workspace != f.acme.ID || (e.Target != nil && e.Target.ID == f.defUser.ID) {
			t.Errorf("workspace admin reads entry %+v", e)
		}
	}
	var tok struct {
		Secret string `json:"secret"`
	}
	mustDecode(t, f.send("POST", "/api/tokens", map[string]any{"name": "shop", "role": "operator"}, f.res), http.StatusCreated, &tok)
	if got := f.list(t, "/api/users", withToken(tok.Secret)); len(got) != 1 || got[0] != f.acmeUser.ID {
		t.Errorf("token of a workspace admin lists %v", got)
	}
	if rec := f.send("DELETE", "/api/users/"+f.defUser.ID, nil, withToken(tok.Secret)); rec.Code != http.StatusNotFound {
		t.Errorf("token deletes another workspace's user: %d", rec.Code)
	}
	if got := f.list(t, "/api/tokens", f.apiFixtureAuth()); len(got) != 1 {
		t.Errorf("owner lists tokens %v", got)
	}
}

// The user count covers the users the caller may read, narrowed by
// ?workspace= as the list is.
func TestCountUsersKeepsToTheScope(t *testing.T) {
	f := newTenancy(t)
	for _, c := range []struct {
		path string
		auth func(*http.Request)
		want int
	}{
		{"/api/users/count", f.apiFixtureAuth(), 2},
		{"/api/users/count?workspace=" + f.acme.ID, f.apiFixtureAuth(), 1},
		{"/api/users/count", f.res, 1},
		{"/api/users/count?workspace=" + store.DefaultWorkspace, f.res, 0},
	} {
		var got struct {
			Total *int `json:"total"`
		}
		mustDecode(t, f.send("GET", c.path, nil, c.auth), http.StatusOK, &got)
		if got.Total == nil || *got.Total != c.want {
			t.Errorf("%s = %v, want %d", c.path, got.Total, c.want)
		}
	}
}

// A user's view carries the device limit that applies to them: their own,
// or the panel default (3), held to their workspace's cap.
func TestUserViewShowsEffectiveDeviceLimit(t *testing.T) {
	f := newTenancy(t)
	mustDecode(t, f.call("PATCH", "/api/workspaces/"+f.acme.ID, map[string]any{"quota": map[string]any{"max_device_limit": 2}}),
		http.StatusOK, nil)
	var capped, own userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "acme-2", "workspace": f.acme.ID}), http.StatusCreated, &capped)
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "panel-2", "device_limit": 5}), http.StatusCreated, &own)
	if capped.DeviceLimit != nil || capped.EffectiveDeviceLimit != 2 || own.EffectiveDeviceLimit != 5 {
		t.Errorf("created: capped %v/%d, own %d; want null/2 and 5", capped.DeviceLimit, capped.EffectiveDeviceLimit, own.EffectiveDeviceLimit)
	}
	var list []userView
	mustDecode(t, f.call("GET", "/api/users", nil), http.StatusOK, &list)
	want := map[string]int{f.defUser.ID: 3, capped.ID: 2, own.ID: 5}
	for _, u := range list {
		if limit, ok := want[u.ID]; ok && u.EffectiveDeviceLimit != limit {
			t.Errorf("%s lists effective limit %d, want %d", u.Name, u.EffectiveDeviceLimit, limit)
		}
	}
}

// The token list shows what a workspace admin's role token can do, as the
// token itself sees it, not the panel-wide permissions of its role.
func TestWorkspaceRoleTokenListsWhatItCanDo(t *testing.T) {
	f := newTenancy(t)
	var created struct {
		Token  tokenView `json:"token"`
		Secret string    `json:"secret"`
	}
	mustDecode(t, f.send("POST", "/api/tokens", map[string]any{"name": "shop", "role": "operator"}, f.res), http.StatusCreated, &created)
	var me meView
	mustDecode(t, f.send("GET", "/api/me", nil, withToken(created.Secret)), http.StatusOK, &me)
	var listed []tokenView
	mustDecode(t, f.send("GET", "/api/tokens", nil, f.res), http.StatusOK, &listed)
	if len(listed) != 1 || !slices.Equal(listed[0].Scopes, me.Permissions) || !slices.Equal(created.Token.Scopes, me.Permissions) {
		t.Fatalf("listed %+v, created %v; the token holds %v", listed, created.Token.Scopes, me.Permissions)
	}
	if slices.Contains(me.Permissions, authz.NodesManage) {
		t.Errorf("a workspace token holds %s", authz.NodesManage)
	}
}

// A workspace admin grants roles only in their workspace, never a
// panel-wide role, and creates users and groups there by default.
func TestWorkspaceAdminGrantsAndCreates(t *testing.T) {
	f := newTenancy(t)
	for body, want := range map[string]int{
		`{"username":"v1","role":"viewer"}`:                                                  http.StatusForbidden,
		`{"username":"v2","workspaces":[{"workspace":"default","role":"viewer"}]}`:           http.StatusBadRequest,
		`{"username":"v3","workspaces":[{"workspace":"` + f.acme.ID + `","role":"owner"}]}`:  http.StatusBadRequest,
		`{"username":"v4","workspaces":[{"workspace":"` + f.acme.ID + `","role":"viewer"}]}`: http.StatusCreated,
	} {
		var m map[string]any
		_ = json.Unmarshal([]byte(body), &m)
		if rec := f.send("POST", "/api/admins", m, f.res); rec.Code != want {
			t.Errorf("create admin %s: %d, want %d", body, rec.Code, want)
		}
	}
	var u userView
	mustDecode(t, f.send("POST", "/api/users", map[string]any{"name": "acme-2"}, f.res), http.StatusCreated, &u)
	if u.Workspace != f.acme.ID || len(u.Groups) != 1 || u.Groups[0] != f.acmeGroup {
		t.Errorf("user made by a workspace admin: %+v", u)
	}
	rec := f.send("POST", "/api/users", map[string]any{"name": "acme-3"}, f.res)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), errQuotaUsers) {
		t.Errorf("third user past max_users 2: %d %s", rec.Code, rec.Body)
	}
	rec = f.send("POST", "/api/users", map[string]any{"name": "x", "groups": []string{f.defGroup}, "workspace": f.acme.ID}, f.apiFixtureAuth())
	if rec.Code != http.StatusBadRequest {
		t.Errorf("acme user in the default workspace's group: %d", rec.Code)
	}
	var me meView
	mustDecode(t, f.send("GET", "/api/me", nil, f.res), http.StatusOK, &me)
	if !me.WorkspaceAdmin || len(me.Workspaces) != 1 || me.Workspaces[0].Role != authz.RoleAdmin {
		t.Errorf("me = %+v", me)
	}
}

// apiFixtureAuth is the owner's session, for send.
func (f *tenancy) apiFixtureAuth() func(*http.Request) { return withCookie(f.cookie) }

// A workspace admin's usage figures are their workspace's: the top users
// and the traffic series count acme's users only, and a channel of acme
// takes acme's events only.
func TestWorkspaceUsageAndEvents(t *testing.T) {
	f := newTenancy(t)
	ctx := context.Background()
	n := f.addNodeIn(t, "shared", f.defGroup, realityNode())
	usage := map[string]int64{f.acmeUser.ID: 100, f.defUser.ID: 5000}
	if _, err := f.p.Store.RecordPoll(ctx, n.ID, panelsync.PollRequest{Seq: 2, Usage: usage}, "", f.now); err != nil {
		t.Fatal(err)
	}
	var top struct {
		Users []store.UserUsage `json:"users"`
	}
	mustDecode(t, f.send("GET", "/api/usage/top", nil, f.res), http.StatusOK, &top)
	if len(top.Users) != 1 || top.Users[0].ID != f.acmeUser.ID {
		t.Errorf("top users for acme = %+v", top.Users)
	}
	var fleet usageView
	mustDecode(t, f.send("GET", "/api/usage?range=24h", nil, f.res), http.StatusOK, &fleet)
	if fleet.TotalBytes != 100 || fleet.Rate != nil {
		t.Errorf("acme traffic = %d bytes, rate %v; want 100 and no fleet rate", fleet.TotalBytes, fleet.Rate)
	}
	if rec := f.send("GET", "/api/usage?scope=node&id="+n.ID, nil, f.res); rec.Code != http.StatusNotFound {
		t.Errorf("node usage for a workspace admin: %d", rec.Code)
	}

	if err := f.p.notifications().ScanAudit(ctx); err != nil {
		t.Fatal(err)
	}
	due, err := f.p.Store.DueDeliveries(ctx, f.now.Add(time.Minute), 100)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, d := range due {
		got[d.Channel.ID]++
	}
	if got[f.acmeChannel.ID] != 1 || got[f.panelChannel.ID] != 2 {
		t.Errorf("deliveries per channel = %v; want acme's 1 (acme-1 created), the panel's 2", got)
	}
}

// A workspace admin's import dry run checks names against its own
// workspace only, so it cannot list the names used in other workspaces;
// the import itself is refused like creating that user would be.
func TestWorkspaceImportHidesOtherNames(t *testing.T) {
	f := newTenancy(t)
	data := `[{"name": "acme-1"}, {"name": "panel-1"}]`
	for _, dry := range []bool{true, false} {
		var rep importReport
		body := map[string]any{"format": "json", "data": data, "dry_run": dry, "workspace": f.acme.ID}
		if err := json.NewDecoder(f.send("POST", "/api/users/import", body, f.res).Body).Decode(&rep); err != nil {
			t.Fatal(err)
		}
		want := []string{errDuplicateName, ""}
		if !dry {
			want[1] = errDuplicateName
		}
		if len(rep.Rows) != 2 || rep.Rows[0].Error != want[0] || rep.Rows[1].Error != want[1] {
			t.Errorf("dry run %v: %+v, want errors %q", dry, rep.Rows, want)
		}
	}
}
