package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// setupOIDC points the fixture at a fake provider with extra settings.
func (f *apiFixture) setupOIDC(t *testing.T, idp *fakeIdP, extra map[string]any) {
	t.Helper()
	f.p.ConsoleURL = testConsole
	cfg := map[string]any{
		"enabled": true, "name": "Company SSO", "issuer": idp.issuer(), "client_id": testClientID,
		"client_secret": "s3cret", "scopes": []string{"email", "profile"},
	}
	for k, v := range extra {
		cfg[k] = v
	}
	rec := f.call("PUT", "/api/auth/settings", map[string]any{"require_2fa": false, "password_login": true, "oidc": cfg})
	if rec.Code != http.StatusOK {
		t.Fatalf("configure OIDC: %d %s", rec.Code, rec.Body)
	}
}

// oidcRun starts an OIDC sign-in (or, with a session cookie and link, a
// link), lets the provider answer with claims, edits the callback query
// with tamper, and returns the callback's answer.
func (f *apiFixture) oidcRun(t *testing.T, idp *fakeIdP, claims map[string]any, tamper func(url.Values), session *http.Cookie) (string, *http.Cookie) {
	t.Helper()
	path := "/api/auth/oidc/start"
	if session != nil {
		path = "/api/me/oidc/link"
	}
	rec := f.request("POST", path, nil, session)
	var start struct{ URL string }
	mustDecode(t, rec, http.StatusOK, &start)
	step := cookieFrom(rec, oidcCookie)
	if step == nil || step.SameSite != http.SameSiteLaxMode || step.Path != oidcPath {
		t.Fatalf("step cookie %+v", step)
	}
	q := idp.authorize(t, start.URL, claims)
	if tamper != nil {
		tamper(q)
	}
	rec = f.request("GET", "/api/auth/oidc/callback?"+q.Encode(), nil, step)
	if rec.Code != http.StatusOK {
		t.Fatalf("callback: %d", rec.Code)
	}
	return rec.Body.String(), cookieFrom(rec, sessionCookie)
}

// A provider account linked from the account page signs in as that admin.
func TestOIDCSignInAsLinkedAdmin(t *testing.T) {
	idp := newFakeIdP(t)
	f := newAPIFixture(t)
	f.login(t)
	f.setupOIDC(t, idp, nil)
	if _, s := f.oidcRun(t, idp, nil, nil, nil); s != nil {
		t.Fatal("an unlinked account signed in")
	}
	if page, _ := f.oidcRun(t, idp, nil, nil, f.cookie); !strings.Contains(page, "/account") {
		t.Fatalf("link page %s", page)
	}
	page, session := f.oidcRun(t, idp, nil, nil, nil)
	if session == nil || !strings.Contains(page, `url=/"`) {
		t.Fatalf("linked sign-in: %s", page)
	}
	var me meView
	mustDecode(t, f.request("GET", "/api/me", nil, session), http.StatusOK, &me)
	if me.Username != "root" {
		t.Fatalf("signed in as %q", me.Username)
	}
	if entries := f.audit(t, "action=auth.oidc_login"); len(entries.Items) != 1 {
		t.Fatalf("oidc_login entries = %+v", entries.Items)
	}
}

// What the callback refuses: a state or nonce that does not match, a
// domain not allowed, an account not linked while auto-create is off.
func TestOIDCRefusals(t *testing.T) {
	idp := newFakeIdP(t)
	f := newAPIFixture(t)
	f.login(t)
	f.setupOIDC(t, idp, map[string]any{"allowed_domains": []string{"Example.com"}})
	ok := map[string]any{"email": "root@example.com", "email_verified": true}
	f.oidcRun(t, idp, ok, nil, f.cookie)
	for _, c := range []struct {
		name   string
		claims map[string]any
		tamper func(url.Values)
		reason string
	}{
		{"state", ok, func(q url.Values) { q.Set("state", "forged") }, "oidc_state"},
		{"nonce", map[string]any{"email": "root@example.com", "email_verified": true, "nonce": "other"}, nil, "oidc_nonce"},
		{"domain", map[string]any{"email": "root@evil.example", "email_verified": true}, nil, "oidc_domain"},
		{"unverified", map[string]any{"email": "root@example.com", "email_verified": false}, nil, "oidc_domain"},
		{"no email_verified", map[string]any{"email": "root@example.com"}, nil, "oidc_domain"},
		{"not linked", map[string]any{"email": "eve@example.com", "email_verified": true, "sub": "user-2"}, nil, "oidc_not_linked"},
	} {
		page, session := f.oidcRun(t, idp, c.claims, c.tamper, nil)
		if session != nil || !strings.Contains(page, "error="+c.reason) {
			t.Errorf("%s: page %s, session %v", c.name, page, session)
		}
	}
	if _, session := f.oidcRun(t, idp, ok, nil, nil); session == nil {
		t.Fatal("the linked account no longer signs in")
	}
	// A callback without the step's cookie is refused.
	rec := f.request("GET", "/api/auth/oidc/callback?code=x&state=y", nil)
	if !strings.Contains(rec.Body.String(), "error=oidc_expired") || cookieFrom(rec, sessionCookie) != nil {
		t.Fatalf("callback without a cookie: %s", rec.Body)
	}
}

// With auto-create on, a new account becomes an admin with the role its
// groups map to; an account in no mapped group is refused.
func TestOIDCAutoCreateMapsGroupsToRoles(t *testing.T) {
	idp := newFakeIdP(t)
	f := newAPIFixture(t)
	f.login(t)
	f.setupOIDC(t, idp, map[string]any{
		"auto_create": true, "groups_claim": "groups",
		"role_map": []map[string]any{{"group": "veil-ops", "role": "operator"}, {"group": "veil-admins", "role": "admin"}},
	})
	claims := map[string]any{"sub": "alice-1", "preferred_username": "alice", "groups": []string{"staff", "veil-ops"}}
	if _, session := f.oidcRun(t, idp, claims, nil, nil); session == nil {
		t.Fatal("auto-create refused")
	}
	a, err := f.p.Store.GetAdmin(context.Background(), "alice")
	if err != nil || a.Role != authz.RoleOperator {
		t.Fatalf("alice = %+v, %v", a, err)
	}
	claims["groups"] = []string{"veil-admins"}
	if _, session := f.oidcRun(t, idp, claims, nil, nil); session == nil {
		t.Fatal("second sign-in refused")
	}
	if a, _ := f.p.Store.GetAdmin(context.Background(), "alice"); a.Role != authz.RoleAdmin {
		t.Fatalf("role after the groups changed: %s", a.Role)
	}
	page, session := f.oidcRun(t, idp, map[string]any{"sub": "bob-1", "preferred_username": "bob", "groups": []string{"staff"}}, nil, nil)
	if session != nil || !strings.Contains(page, "error=oidc_no_role") {
		t.Fatalf("unmapped account: %s", page)
	}
	// An account named like an existing admin is not linked to them.
	page, session = f.oidcRun(t, idp, map[string]any{"sub": "x-1", "preferred_username": "root", "groups": []string{"veil-ops"}}, nil, nil)
	if session != nil || !strings.Contains(page, "error=oidc_username_taken") {
		t.Fatalf("taken name: %s", page)
	}
}

// An issuer that ends in "/" is kept as entered: discovery and the ID
// token must match it exactly.
func TestOIDCIssuerWithTrailingSlash(t *testing.T) {
	idp := newFakeIdP(t)
	idp.slash = true
	f := newAPIFixture(t)
	f.login(t)
	f.setupOIDC(t, idp, nil)
	f.oidcRun(t, idp, map[string]any{"email": "root@example.com"}, nil, f.cookie)
	if _, session := f.oidcRun(t, idp, map[string]any{"email": "root@example.com"}, nil, nil); session == nil {
		t.Fatal("no session after signing in through an issuer ending in /")
	}
}

// A mapped account in several workspaces keeps its other sessions when it
// signs in again with the same groups, whatever order the role map lists
// the workspaces in.
func TestOIDCSameWorkspaceRolesKeepSessions(t *testing.T) {
	idp := newFakeIdP(t)
	f := newAPIFixture(t)
	f.login(t)
	ctx := context.Background()
	var ids []string
	for _, name := range []string{"Alpha", "Beta"} {
		ws, err := f.p.Store.CreateWorkspace(ctx, name, store.WorkspaceQuota{}, f.p.now())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, ws.ID)
	}
	slices.Sort(ids)
	f.setupOIDC(t, idp, map[string]any{
		"auto_create": true, "groups_claim": "groups",
		"role_map": []map[string]any{ // the later workspace ID first
			{"group": "g-b", "role": "viewer", "workspace": ids[1]},
			{"group": "g-a", "role": "viewer", "workspace": ids[0]},
		},
	})
	claims := map[string]any{"sub": "carol-1", "preferred_username": "carol", "groups": []string{"g-a", "g-b"}}
	_, first := f.oidcRun(t, idp, claims, nil, nil)
	if first == nil {
		t.Fatal("first sign-in refused")
	}
	if _, second := f.oidcRun(t, idp, claims, nil, nil); second == nil {
		t.Fatal("second sign-in refused")
	}
	if rec := f.request("GET", "/api/me", nil, first); rec.Code != http.StatusOK {
		t.Fatalf("the first session ended: %d", rec.Code)
	}
}

// A database failure while creating an admin for a new account is
// answered as the provider step being unavailable, not as an account
// without a role.
func TestOIDCAutoCreateStoreFailure(t *testing.T) {
	f := newAPIFixture(t)
	if err := f.p.Store.Close(); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/oidc/callback", nil)
	claims := oidcClaims{Subject: "dave-1", Username: "dave"}
	if _, ok := f.p.createOIDCAdmin(rec, req, "https://idp.example", claims, authz.RoleViewer, nil); ok {
		t.Fatal("created an admin with the database closed")
	}
	if !strings.Contains(rec.Body.String(), "error="+errOIDCUnavailable) {
		t.Fatalf("answer %d %s", rec.Code, rec.Body)
	}
}

// The audit entry of a settings change names every provider field that
// changed, the claims and scopes included, and never the client secret.
func TestOIDCSettingsChangesAreAudited(t *testing.T) {
	idp := newFakeIdP(t)
	f := newAPIFixture(t)
	f.login(t)
	f.setupOIDC(t, idp, nil)
	f.setupOIDC(t, idp, map[string]any{
		"name": "Staff SSO", "username_claim": "email", "groups_claim": "roles",
		"scopes": []string{"email", "groups"}, "client_secret": "n3w",
	})
	page := f.audit(t, "action=auth.settings_update")
	var detail struct {
		Changes map[string]json.RawMessage `json:"changes"`
	}
	if len(page.Items) == 0 || json.Unmarshal(page.Items[0].Detail, &detail) != nil {
		t.Fatalf("settings entries = %+v", page.Items)
	}
	for _, field := range []string{"oidc_name", "oidc_username_claim", "oidc_groups_claim", "oidc_scopes"} {
		if detail.Changes[field] == nil {
			t.Errorf("%s not recorded: %s", field, page.Items[0].Detail)
		}
	}
	if string(detail.Changes["oidc_client_secret"]) != "true" || strings.Contains(string(page.Items[0].Detail), "n3w") {
		t.Errorf("client secret in the entry: %s", page.Items[0].Detail)
	}
}

// Without a console URL there is no address for the provider to send the
// browser back to, so an OIDC sign-in does not start; the settings still
// read, with no URLs to register.
func TestOIDCNeedsAConsoleURL(t *testing.T) {
	idp := newFakeIdP(t)
	f := newAPIFixture(t)
	f.login(t)
	f.setupOIDC(t, idp, nil)
	f.p.ConsoleURL = ""
	var body map[string]string
	mustDecode(t, f.request("POST", "/api/auth/oidc/start", nil), http.StatusConflict, &body)
	if body["error"] != errOIDCUnavailable {
		t.Fatalf("start without a console URL: %v", body)
	}
	var view signInSettingsView
	mustDecode(t, f.call("GET", "/api/auth/settings", nil), http.StatusOK, &view)
	if view.ConsoleURL != "" || view.RedirectURL != "" || !view.OIDC.Enabled {
		t.Fatalf("settings = %+v", view)
	}
}

// A slow provider holds back only the requests that wait for it: while
// one sign-in waits for discovery, another gives up at its own deadline
// rather than queueing behind the first.
func TestOIDCDiscoveryDoesNotQueueSignIns(t *testing.T) {
	idp := newFakeIdP(t)
	f := newAPIFixture(t)
	f.login(t)
	f.setupOIDC(t, idp, nil)
	arrived, release := idp.holdDiscovery(t)

	first := make(chan error, 1)
	go func() {
		_, err := f.p.oidcClient(context.Background())
		first <- err
	}()
	<-arrived
	second := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_, err := f.p.oidcClient(ctx)
		second <- err
	}()
	select {
	case err := <-second:
		if err == nil {
			t.Fatal("the second sign-in got a client past its deadline")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the second sign-in waited for the first one's discovery")
	}
	release()
	if err := <-first; err != nil {
		t.Fatalf("first sign-in: %v", err)
	}
}
