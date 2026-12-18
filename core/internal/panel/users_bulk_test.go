package panel

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

type bulkView struct {
	Results []bulkUserResult `json:"results"`
}

// bulk sends a bulk user request as auth and decodes a 200 answer.
func (f *apiFixture) bulk(t *testing.T, body map[string]any, auth func(*http.Request)) []bulkUserResult {
	t.Helper()
	var v bulkView
	mustDecode(t, f.send("POST", "/api/users/bulk", body, auth), http.StatusOK, &v)
	return v.Results
}

// A bulk edit changes every user it can and reports the rest, in request
// order without repeats; each change is recorded as the single edit is.
func TestBulkPatchReportsEachUser(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var alice, bob userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &alice)
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "bob"}), http.StatusCreated, &bob)

	got := f.bulk(t, map[string]any{"action": "patch", "ids": []string{bob.ID, "nope", alice.ID, bob.ID},
		"patch": map[string]any{"note": "vip", "quota_bytes": 500}}, withCookie(f.cookie))
	want := []bulkUserResult{{ID: bob.ID}, {ID: "nope", Code: errNotFound}, {ID: alice.ID}}
	if !slices.Equal(got, want) {
		t.Fatalf("results = %+v, want %+v", got, want)
	}
	for _, u := range []userView{alice, bob} {
		got, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), u.ID)
		if err != nil || got.Note != "vip" || got.Quota == nil || *got.Quota != 500 {
			t.Errorf("%s after bulk: %+v, %v", u.Name, got, err)
		}
		entries := f.audit(t, "action=user.update&target="+u.ID).Items
		if len(entries) != 1 || entries[0].Target.Label != u.Name || entries[0].Actor != "root" {
			t.Errorf("%s audit = %+v, want one user.update", u.Name, entries)
		}
	}
	if got := f.audit(t, "action=users.bulk").Items; len(got) != 1 {
		t.Errorf("bulk entries = %+v, want one", got)
	}
}

// Usage resets and deletions go through the same way.
func TestBulkResetUsageAndDelete(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var alice userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &alice)

	if got := f.bulk(t, map[string]any{"action": "reset_usage", "ids": []string{alice.ID}}, withCookie(f.cookie)); !slices.Equal(got, []bulkUserResult{{ID: alice.ID}}) {
		t.Errorf("reset usage = %+v", got)
	}
	if got := f.audit(t, "action=user.reset_usage").Items; len(got) != 1 || got[0].Target.ID != alice.ID {
		t.Errorf("reset usage audit = %+v", got)
	}
	if got := f.bulk(t, map[string]any{"action": "delete", "ids": []string{alice.ID}}, withCookie(f.cookie)); !slices.Equal(got, []bulkUserResult{{ID: alice.ID}}) {
		t.Errorf("delete = %+v", got)
	}
	if _, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), alice.ID); err == nil {
		t.Error("alice is still there")
	}
	if got := f.audit(t, "action=user.delete").Items; len(got) != 1 || got[0].Target.Label != "alice" {
		t.Errorf("delete audit = %+v", got)
	}
}

// A workspace admin's bulk request reaches their own users only; another
// workspace's user answers not_found and stays as it was.
func TestBulkKeepsToTheCallersWorkspaces(t *testing.T) {
	f := newTenancy(t)
	got := f.bulk(t, map[string]any{"action": "delete", "ids": []string{f.defUser.ID, f.acmeUser.ID}}, f.res)
	want := []bulkUserResult{{ID: f.defUser.ID, Code: errNotFound}, {ID: f.acmeUser.ID}}
	if !slices.Equal(got, want) {
		t.Fatalf("results = %+v, want %+v", got, want)
	}
	if _, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), f.defUser.ID); err != nil {
		t.Errorf("the other workspace's user: %v", err)
	}
}

// Each action needs what its single route needs: billing may extend users
// in bulk but not tag them, and may not delete them at all.
func TestBulkNeedsTheSingleRoutesPermission(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var alice userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &alice)
	billing := withCookie(f.signIn(t, "bill", authz.RoleBilling))
	ids := []string{alice.ID}

	if got := f.bulk(t, map[string]any{"action": "patch", "ids": ids, "patch": map[string]any{"expires_at": f.now.Unix() + 86400}}, billing); !slices.Equal(got, []bulkUserResult{{ID: alice.ID}}) {
		t.Errorf("billing extends: %+v", got)
	}
	if got := f.bulk(t, map[string]any{"action": "patch", "ids": ids, "patch": map[string]any{"tags": []string{"x"}}}, billing); !slices.Equal(got, []bulkUserResult{{ID: alice.ID, Code: errForbidden}}) {
		t.Errorf("billing tags: %+v", got)
	}
	if rec := f.send("POST", "/api/users/bulk", map[string]any{"action": "delete", "ids": ids}, billing); rec.Code != http.StatusForbidden {
		t.Errorf("billing deletes: %d, want 403", rec.Code)
	}
}

// A malformed request is refused whole, before any user is touched.
func TestBulkRefusesABadRequest(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var alice userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &alice)
	tooMany := make([]string, maxBulkUsers+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprint("u", i)
	}
	ids := []string{alice.ID}
	for name, body := range map[string]map[string]any{
		"unknown action":     {"action": "rename", "ids": ids},
		"no ids":             {"action": "delete", "ids": []string{}},
		"too many ids":       {"action": "delete", "ids": tooMany},
		"patch without body": {"action": "patch", "ids": ids},
		"body without patch": {"action": "delete", "ids": ids, "patch": map[string]any{"note": "x"}},
		"bad patch":          {"action": "patch", "ids": ids, "patch": map[string]any{"tags": []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}}},
	} {
		if rec := f.call("POST", "/api/users/bulk", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, rec.Code)
		}
	}
	if _, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), alice.ID); err != nil {
		t.Errorf("alice after refused requests: %v", err)
	}
}
