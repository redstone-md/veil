package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// send is call with the credentials auth puts on the request instead of
// the fixture's session.
func (f *apiFixture) send(method, path string, body any, auth func(*http.Request)) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	auth(req)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func withCookie(c *http.Cookie) func(*http.Request) { return func(r *http.Request) { r.AddCookie(c) } }

func withToken(token string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
}

// signIn adds an admin with role and returns their session cookie.
func (f *apiFixture) signIn(t *testing.T, username string, role authz.Role) *http.Cookie {
	t.Helper()
	if err := f.p.Store.CreateAdmin(context.Background(), username, "password1", role); err != nil {
		t.Fatal(err)
	}
	rec := f.send("POST", "/api/login", map[string]string{"username": username, "password": "password1"}, func(*http.Request) {})
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	t.Fatalf("login as %s: %d", username, rec.Code)
	return nil
}

// Every route is public, admits anyone signed in, or names a valid
// permission, and exactly one of these: a rule with none refuses everyone,
// and a public route ignores the rest of its rule. Every route says what
// it does.
func TestEveryRouteHasARule(t *testing.T) {
	for _, rt := range (&Panel{}).apiRoutes() {
		rule := rt.rule
		kinds := 0
		for _, set := range []bool{rule.public, rule.signedIn, rule.perm != ""} {
			if set {
				kinds++
			}
		}
		switch {
		case kinds != 1:
			t.Errorf("%s: want exactly one of public, signedIn or a permission", rt.pattern())
		case rule.perm != "" && !rule.perm.Valid():
			t.Errorf("%s requires unknown permission %q", rt.pattern(), rule.perm)
		case rule.public && rule != (routeRule{public: true}):
			t.Errorf("%s: a public route takes no other rule", rt.pattern())
		case rule.object != "" && rule.perm == "":
			t.Errorf("%s: an object route needs a permission to check in its workspace", rt.pattern())
		}
		if rt.summary == "" {
			t.Errorf("%s has no summary", rt.pattern())
		}
	}
}

// A viewer reads users but cannot change them; billing may extend a user
// but not rename their tags.
func TestRolesLimitUserWrites(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)

	viewer := withCookie(f.signIn(t, "vera", authz.RoleViewer))
	if rec := f.send("GET", "/api/users", nil, viewer); rec.Code != http.StatusOK {
		t.Fatalf("viewer list users: %d", rec.Code)
	}
	if rec := f.send("PATCH", "/api/users/"+u.ID, map[string]any{"quota_bytes": 1}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer patch user: %d, want 403", rec.Code)
	}

	billing := withCookie(f.signIn(t, "bill", authz.RoleBilling))
	if rec := f.send("PATCH", "/api/users/"+u.ID, map[string]any{"expires_at": f.now.Unix() + 86400}, billing); rec.Code != http.StatusOK {
		t.Fatalf("billing extends user: %d %s", rec.Code, rec.Body)
	}
	if rec := f.send("PATCH", "/api/users/"+u.ID, map[string]any{"tags": []string{"x"}}, billing); rec.Code != http.StatusForbidden {
		t.Fatalf("billing edits tags: %d, want 403", rec.Code)
	}
}

// Disabling an admin ends their open sessions at once.
func TestDisabledAdminSessionStops(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	ops := withCookie(f.signIn(t, "ops", authz.RoleOperator))
	if rec := f.send("GET", "/api/users", nil, ops); rec.Code != http.StatusOK {
		t.Fatalf("operator before: %d", rec.Code)
	}
	mustDecode(t, f.call("PATCH", "/api/admins/ops", map[string]any{"disabled": true}), http.StatusOK, nil)
	if rec := f.send("GET", "/api/users", nil, ops); rec.Code != http.StatusUnauthorized {
		t.Fatalf("disabled operator: %d, want 401", rec.Code)
	}
}

// Nobody can demote themselves, and an admin cannot touch an owner.
func TestOwnersAreProtected(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	if rec := f.call("PATCH", "/api/admins/root", map[string]any{"role": "viewer"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("self demotion: %d, want 400", rec.Code)
	}
	boss := withCookie(f.signIn(t, "boss", authz.RoleAdmin))
	if rec := f.send("PATCH", "/api/admins/root", map[string]any{"role": "viewer"}, boss); rec.Code != http.StatusForbidden {
		t.Fatalf("admin demotes owner: %d, want 403", rec.Code)
	}
	if rec := f.send("POST", "/api/admins", map[string]any{"username": "x", "role": "owner"}, boss); rec.Code != http.StatusForbidden {
		t.Fatalf("admin creates owner: %d, want 403", rec.Code)
	}
}

// A read-scoped token reads users and nothing more: no writes, no tokens.
// Bearer requests skip the JSON content-type rule, which guards cookies.
func TestTokenScopes(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var created struct {
		Secret string `json:"secret"`
	}
	mustDecode(t, f.call("POST", "/api/tokens", map[string]any{"name": "crm", "scopes": []string{"users:read"}}), http.StatusCreated, &created)
	tok := withToken(created.Secret)

	req := httptest.NewRequest("GET", "/api/users", nil)
	tok(req)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("token lists users: %d", rec.Code)
	}
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/users"},
		{"POST", "/api/tokens"},
		{"GET", "/api/admins"},
	} {
		if rec := f.send(c.method, c.path, map[string]any{"name": "x", "scopes": []string{"users:read"}}, tok); rec.Code != http.StatusForbidden {
			t.Errorf("token %s %s: %d, want 403", c.method, c.path, rec.Code)
		}
	}
	mustDecode(t, f.call("DELETE", "/api/tokens/"+created.Secret[4:20], nil), http.StatusNoContent, nil)
	if rec := f.send("GET", "/api/users", nil, tok); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d, want 401", rec.Code)
	}
}

// A token never does more than its creator's role allows today: demoting
// the creator narrows their tokens too.
func TestTokenFollowsCreatorRole(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	boss := withCookie(f.signIn(t, "boss", authz.RoleAdmin))
	var created struct {
		Secret string `json:"secret"`
	}
	mustDecode(t, f.send("POST", "/api/tokens", map[string]any{"name": "ci", "scopes": []string{"settings:write"}}, boss), http.StatusCreated, &created)
	if rec := f.send("GET", "/api/defaults", nil, withToken(created.Secret)); rec.Code != http.StatusOK {
		t.Fatalf("token before demotion: %d", rec.Code)
	}
	mustDecode(t, f.call("PATCH", "/api/admins/boss", map[string]any{"role": "viewer"}), http.StatusOK, nil)
	if rec := f.send("PUT", "/api/defaults", map[string]any{}, withToken(created.Secret)); rec.Code != http.StatusForbidden {
		t.Fatalf("token after demotion: %d, want 403", rec.Code)
	}
	// The token list shows it narrowed: settings:write implied
	// settings:read, which a viewer still holds.
	var listed []tokenView
	mustDecode(t, f.call("GET", "/api/tokens", nil), http.StatusOK, &listed)
	if len(listed) != 1 || !slices.Equal(listed[0].Scopes, []authz.Permission{authz.SettingsRead}) {
		t.Fatalf("tokens after demotion = %+v", listed)
	}
	if rec := f.send("POST", "/api/tokens", map[string]any{"name": "x", "scopes": []string{"admins:manage"}}, withCookie(f.cookie)); rec.Code != http.StatusBadRequest {
		t.Fatalf("token with admins:manage: %d, want 400", rec.Code)
	}
}

// A token made for a role stands for that role: the store keeps the role,
// not a copy of its permissions, so the token holds what the role grants
// tokens at each request. A token made with scopes keeps those scopes.
func TestRoleTokenStandsForItsRole(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var created struct {
		Token  tokenView `json:"token"`
		Secret string    `json:"secret"`
	}
	mustDecode(t, f.call("POST", "/api/tokens", map[string]any{"name": "ops", "role": "operator"}), http.StatusCreated, &created)
	want := tokenPermissions(store.APIToken{Role: authz.RoleOperator}).List()
	if created.Token.Role != authz.RoleOperator || !slices.Equal(created.Token.Scopes, want) {
		t.Fatalf("token = %+v, want role operator with %v", created.Token, want)
	}
	list, err := f.p.Store.ListAPITokens(context.Background())
	if err != nil || len(list) != 1 || list[0].Role != authz.RoleOperator || len(list[0].Scopes) != 0 {
		t.Fatalf("stored = %+v, %v", list, err)
	}
	var me meView
	mustDecode(t, f.send("GET", "/api/me", nil, withToken(created.Secret)), http.StatusOK, &me)
	if !slices.Equal(me.Permissions, want) {
		t.Fatalf("token permissions %v, want %v", me.Permissions, want)
	}
	for _, perm := range want {
		if !perm.TokenGrantable() || !authz.RoleOperator.Can(perm) {
			t.Errorf("%s is not the operator's to give a token", perm)
		}
	}
}
