package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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
	if rec := f.send("POST", "/api/users/bulk", map[string]any{"action": "patch", "ids": ids, "patch": map[string]any{"tags": []string{"x"}}}, billing); rec.Code != http.StatusForbidden {
		t.Errorf("billing tags: %d, want 403", rec.Code)
	}
	if rec := f.send("POST", "/api/users/bulk", map[string]any{"action": "delete", "ids": ids}, billing); rec.Code != http.StatusForbidden {
		t.Errorf("billing deletes: %d, want 403", rec.Code)
	}
}

// userAuditChanges is the "changes" detail of the one entry of action
// on user id.
func (f *apiFixture) userAuditChanges(t *testing.T, action, id string) map[string]json.RawMessage {
	t.Helper()
	entries := f.audit(t, "action="+action+"&target="+id).Items
	if len(entries) != 1 {
		t.Fatalf("%s entries of %s = %+v, want one", action, id, entries)
	}
	var detail struct {
		Changes map[string]json.RawMessage `json:"changes"`
	}
	if err := json.Unmarshal(entries[0].Detail, &detail); err != nil {
		t.Fatal(err)
	}
	return detail.Changes
}

// Extending adds the days to each user's own expiry, counted from now when
// it has passed or there is none, and to an on-hold user's days; billing
// may do it, and each user's change is recorded as an edit.
func TestBulkExtendFromEachUsersExpiry(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	f.now = f.now.Truncate(time.Second)
	day := int64(86400)
	now := f.now.Unix()
	create := func(name string, fields map[string]any) userView {
		fields["name"] = name
		var u userView
		mustDecode(t, f.call("POST", "/api/users", fields), http.StatusCreated, &u)
		return u
	}
	later := create("later", map[string]any{"expires_at": now + 10*day})
	lapsed := create("lapsed", map[string]any{"expires_at": now - 5*day})
	open := create("open", map[string]any{})
	held := create("held", map[string]any{"on_hold_days": 5})
	billing := withCookie(f.signIn(t, "bill", authz.RoleBilling))

	ids := []string{later.ID, lapsed.ID, open.ID, held.ID}
	if got := f.bulk(t, map[string]any{"action": "extend", "ids": ids, "days": 30}, billing); len(got) != 4 || slices.ContainsFunc(got, func(r bulkUserResult) bool { return r.Code != "" }) {
		t.Fatalf("results = %+v, want every user extended", got)
	}
	for _, c := range []struct {
		u       userView
		expires int64
	}{{later, now + 40*day}, {lapsed, now + 30*day}, {open, now + 30*day}} {
		got, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), c.u.ID)
		if err != nil || got.ExpiresAt == nil || got.ExpiresAt.Unix() != c.expires {
			t.Errorf("%s expires %v (%v), want %d", c.u.Name, got.ExpiresAt, err, c.expires)
		}
		if _, ok := f.userAuditChanges(t, "user.update", c.u.ID)["expires_at"]; !ok {
			t.Errorf("%s: the expiry change is not recorded", c.u.Name)
		}
	}
	got, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), held.ID)
	if err != nil || got.OnHoldDays == nil || *got.OnHoldDays != 35 || got.ExpiresAt != nil {
		t.Errorf("held after extend: %+v, %v; want 35 days on hold", got, err)
	}
	if hold := f.userAuditChanges(t, "user.update", held.ID)["on_hold_days"]; string(hold) != `{"from":5,"to":35}` {
		t.Errorf("held's recorded change = %s", hold)
	}
}

// Tags are added to and removed from each user's own list, ignoring case;
// a user they would take past the limit is refused alone. Tagging needs
// users:write.
func TestBulkAddAndRemoveTags(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var tagged, full userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "tagged", "tags": []string{"vip", "eu"}}), http.StatusCreated, &tagged)
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "full", "tags": []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}}), http.StatusCreated, &full)
	tags := func(id string) []string {
		u, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), id)
		if err != nil {
			t.Fatal(err)
		}
		return u.Tags
	}

	got := f.bulk(t, map[string]any{"action": "add_tags", "ids": []string{tagged.ID, full.ID}, "tags": []string{"VIP", "beta"}}, withCookie(f.cookie))
	if want := []bulkUserResult{{ID: tagged.ID}, {ID: full.ID, Code: errBadTags}}; !slices.Equal(got, want) {
		t.Fatalf("add results = %+v, want %+v", got, want)
	}
	if got := tags(tagged.ID); !slices.Equal(got, []string{"vip", "eu", "beta"}) {
		t.Errorf("tags after add = %v", got)
	}
	if got := tags(full.ID); len(got) != 10 {
		t.Errorf("the refused user's tags = %v, want them as they were", got)
	}
	if got := f.bulk(t, map[string]any{"action": "remove_tags", "ids": []string{tagged.ID}, "tags": []string{"EU", "none"}}, withCookie(f.cookie)); !slices.Equal(got, []bulkUserResult{{ID: tagged.ID}}) {
		t.Fatalf("remove results = %+v", got)
	}
	if got := tags(tagged.ID); !slices.Equal(got, []string{"vip", "beta"}) {
		t.Errorf("tags after remove = %v", got)
	}
	if entries := f.audit(t, "action=user.update&target="+tagged.ID).Items; len(entries) != 2 {
		t.Errorf("tagged's audit = %+v, want an edit per action", entries)
	}

	billing := withCookie(f.signIn(t, "bill", authz.RoleBilling))
	if rec := f.send("POST", "/api/users/bulk", map[string]any{"action": "add_tags", "ids": []string{tagged.ID}, "tags": []string{"x"}}, billing); rec.Code != http.StatusForbidden {
		t.Errorf("billing tags: %d, want 403", rec.Code)
	}
}

// Tags added at once by separate requests all land: each is merged into
// the list as stored when it is written.
func TestBulkTagsMergeConcurrentWrites(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)
	want := []string{"a", "b", "c", "d", "e"}
	var wg sync.WaitGroup
	for _, tag := range want {
		wg.Go(func() {
			rec := f.call("POST", "/api/users/bulk", map[string]any{"action": "add_tags", "ids": []string{u.ID}, "tags": []string{tag}})
			if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "code") {
				t.Errorf("adding %s: %d %s", tag, rec.Code, rec.Body)
			}
		})
	}
	wg.Wait()
	got, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(slices.Sorted(slices.Values(got.Tags)), want) {
		t.Errorf("tags = %v, want %v", got.Tags, want)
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
		"unknown action":      {"action": "rename", "ids": ids},
		"no ids":              {"action": "delete", "ids": []string{}},
		"too many ids":        {"action": "delete", "ids": tooMany},
		"patch without body":  {"action": "patch", "ids": ids},
		"body without patch":  {"action": "delete", "ids": ids, "patch": map[string]any{"note": "x"}},
		"bad patch":           {"action": "patch", "ids": ids, "patch": map[string]any{"tags": []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}}},
		"extend without days": {"action": "extend", "ids": ids},
		"no days":             {"action": "extend", "ids": ids, "days": 0},
		"too many days":       {"action": "extend", "ids": ids, "days": store.MaxOnHoldDays + 1},
		"days elsewhere":      {"action": "patch", "ids": ids, "patch": map[string]any{"note": "x"}, "days": 30},
		"extend with tags":    {"action": "extend", "ids": ids, "days": 30, "tags": []string{"x"}},
		"tags without tags":   {"action": "add_tags", "ids": ids},
		"no tags":             {"action": "remove_tags", "ids": ids, "tags": []string{}},
		"bad tag":             {"action": "add_tags", "ids": ids, "tags": []string{" "}},
	} {
		if rec := f.call("POST", "/api/users/bulk", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, rec.Code)
		}
	}
	if _, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), alice.ID); err != nil {
		t.Errorf("alice after refused requests: %v", err)
	}
}
