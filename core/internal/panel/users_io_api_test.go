package panel

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

type importReport struct {
	DryRun  bool           `json:"dry_run"`
	Created int            `json:"created"`
	Rows    []importResult `json:"rows"`
}

// A CSV export of one panel imports into another: names, settings, tags,
// notes and groups (by name) come across, with fresh keys, and a cell a
// spreadsheet would run as a formula is exported behind a quote. A dry run checks
// the same rows and creates nothing; bad rows are reported one by one while
// the good ones are created.
func TestUsersExportImportRoundTrip(t *testing.T) {
	src := newAPIFixture(t)
	src.login(t)
	de := src.newGroup(t, "Germany")
	var alice userView
	mustDecode(t, src.call("POST", "/api/users", map[string]any{
		"name": "alice", "quota_bytes": 1000, "groups": []string{de.ID}, "device_limit": 2,
		"note": "=1+2, \"annual\"", "tags": []string{" vip ", "team;a"}, "reset_strategy": "week", "on_hold_days": 30,
	}), http.StatusCreated, &alice)
	if alice.Status != "on_hold" || !slices.Equal(alice.Tags, []string{"vip", "team;a"}) {
		t.Fatalf("created %+v", alice)
	}
	mustDecode(t, src.call("POST", "/api/users", map[string]any{"name": "bob", "expires_at": src.now.Unix() + 3600}), http.StatusCreated, nil)

	rec := src.call("GET", "/api/users/export?format=csv", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatalf("export: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	csvData := rec.Body.String()
	if !strings.Contains(csvData, `"'=1+2,`) {
		t.Errorf("a note starting with = left unquoted for spreadsheets: %s", csvData)
	}

	dst := newAPIFixture(t)
	dst.login(t)
	dst.newGroup(t, "Germany")
	mustDecode(t, dst.call("POST", "/api/users", map[string]any{"name": "bob"}), http.StatusCreated, nil)

	var dry importReport
	mustDecode(t, dst.call("POST", "/api/users/import", map[string]any{"format": "csv", "data": csvData, "dry_run": true}), http.StatusOK, &dry)
	wantErrs := map[string]string{"alice": "", "bob": errDuplicateName}
	for _, r := range dry.Rows {
		if r.Error != wantErrs[r.Name] || r.ID != "" {
			t.Errorf("dry run row %d: %+v, want error %q and no ID", r.Row, r, wantErrs[r.Name])
		}
	}
	var before []userView
	mustDecode(t, dst.call("GET", "/api/users", nil), http.StatusOK, &before)
	if !dry.DryRun || dry.Created != 0 || len(before) != 1 {
		t.Fatalf("dry run created users: %+v, %d listed", dry, len(before))
	}

	var done importReport
	mustDecode(t, dst.call("POST", "/api/users/import", map[string]any{"format": "csv", "data": csvData}), http.StatusOK, &done)
	if done.Created != 1 || len(done.Rows) != 2 {
		t.Fatalf("import: %+v", done)
	}
	var all []userView
	mustDecode(t, dst.call("GET", "/api/users", nil), http.StatusOK, &all)
	i := slices.IndexFunc(all, func(u userView) bool { return u.Name == "alice" })
	if i < 0 {
		t.Fatalf("alice not imported: %+v", all)
	}
	got := all[i]
	if got.Name != "alice" || got.Status != "on_hold" || *got.OnHoldDays != 30 || got.ExpiresAt != nil ||
		*got.QuotaBytes != 1000 || *got.DeviceLimit != 2 || got.Note != alice.Note ||
		!slices.Equal(got.Tags, alice.Tags) || got.ResetStrategy != "week" || len(got.Groups) != 1 {
		t.Errorf("imported %+v, exported from %+v", got, alice)
	}
	if got.ID == alice.ID {
		t.Error("the import reused the exported ID")
	}

	// The JSON export imports the same way, and a row naming an unknown
	// group or carrying a bad tag is refused on its own.
	var bad importReport
	mustDecode(t, dst.call("POST", "/api/users/import", map[string]any{"format": "json", "data": `[
		{"name": "carol", "groups": ["Mars"]},
		{"name": "dave", "tags": [""]},
		{"name": "erin", "expires_at": "2027-01-01T00:00:00Z"}
	]`}), http.StatusOK, &bad)
	if bad.Created != 1 || bad.Rows[0].Error != errUnknownGroup || bad.Rows[1].Error != errBadTags || bad.Rows[2].Error != "" {
		t.Errorf("json import: %+v", bad)
	}
}

// A row imported as revoked is created revoked in the one write that adds
// it, so no node ever syncs it as active and no half-imported user is left
// behind: it takes one revision, as the plain row before it does.
func TestImportRevokedUserInOneWrite(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var rep importReport
	mustDecode(t, f.call("POST", "/api/users/import", map[string]any{"format": "json",
		"data": `[{"name": "sam"}, {"name": "rita", "status": "revoked"}]`}), http.StatusOK, &rep)
	if rep.Created != 2 {
		t.Fatalf("import: %+v", rep)
	}
	sam, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), rep.Rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	rita, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), rep.Rows[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if rita.Status != "revoked" || rita.Revision != sam.Revision+1 {
		t.Errorf("rita %s at revision %d, sam at %d; want revoked at the next revision", rita.Status, rita.Revision, sam.Revision)
	}
}

// Resetting traffic zeroes Used and lets a user shut out by the quota back
// in at once.
func TestResetUsageReadmitsUser(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice", "quota_bytes": 100}), http.StatusCreated, &u)
	n := f.addNode(t, "n1", realityNode(), 0)
	if _, err := f.p.Store.RecordPoll(context.Background(), n.ID, panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 150}}, "", f.now); err != nil {
		t.Fatal(err)
	}
	mustDecode(t, f.call("POST", "/api/users/"+u.ID+"/reset-usage", nil), http.StatusOK, &u)
	if u.UsedBytes != 0 || u.Status != "active" {
		t.Errorf("after reset: used %d, status %s", u.UsedBytes, u.Status)
	}
	if rec := f.call("POST", "/api/users/nope/reset-usage", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown user: %d", rec.Code)
	}
}

// Notes and tags are checked at the edge: too many tags, an over-long tag
// and an unknown reset strategy are 400 with a code the console maps.
func TestUserMetaValidation(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)
	for body, want := range map[string]map[string]any{
		errBadTags:     {"tags": []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}},
		errBadStrategy: {"reset_strategy": "hourly"},
		errHoldExpiry:  {"on_hold_days": 5, "expires_at": f.now.Unix()},
		errBadHold:     {"on_hold_days": 0},
	} {
		var e struct{ Error string }
		mustDecode(t, f.call("PATCH", "/api/users/"+u.ID, want), http.StatusBadRequest, &e)
		if e.Error != body {
			t.Errorf("%v: error %q, want %q", want, e.Error, body)
		}
	}
}

// Nodes admit an on-hold user as active so their first connection can
// happen; the poll reporting it starts the expiry, which the next answer
// carries.
func TestOnHoldUserReachesNodesAsActive(t *testing.T) {
	f := newSyncFixture(t)
	days := 7
	u, err := f.p.Store.CreateUser(context.Background(), store.User{Name: "held", PubkeyB64: "pk", PrivkeySealed: []byte("x"), OnHoldDays: &days})
	if err != nil {
		t.Fatal(err)
	}
	var resp panelsync.PollResponse
	decode(t, f.poll(t, panelsync.PollRequest{}), http.StatusOK, &resp)
	if len(resp.Users) != 1 || resp.Users[0].Status != "active" || resp.Users[0].ExpiresAt != nil {
		t.Fatalf("on-hold user sent as %+v", resp.Users)
	}
	decode(t, f.poll(t, panelsync.PollRequest{Seq: 1, Revision: resp.Revision, Usage: map[string]int64{u.ID: 10}}), http.StatusOK, &resp)
	if len(resp.Users) != 1 || resp.Users[0].Status != "active" || resp.Users[0].ExpiresAt == nil {
		t.Errorf("after first use: %+v", resp.Users)
	}
}
