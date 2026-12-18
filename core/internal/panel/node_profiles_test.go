package panel

import (
	"database/sql"
	"net/http"
	"testing"
)

// breakProfiles makes every later read of node profiles fail, as a store
// fault would, by renaming their table under the panel. SQLite only.
func breakProfiles(t *testing.T, f *apiFixture) {
	t.Helper()
	path := f.p.Store.Path()
	if path == "" {
		t.Skip("needs a SQLite store")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`ALTER TABLE node_profiles RENAME TO node_profiles_gone`); err != nil {
		t.Fatal(err)
	}
}

// A profile the panel cannot read is an error, not a node whose profile
// looks pending.
func TestUnreadableProfilesFailTheNodeViews(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	n := f.addNode(t, "nl1", realityNode(), 0)
	var pr profileView
	mustDecode(t, f.call("POST", "/api/node-profiles", map[string]any{"name": "edge", "settings": map[string]any{}}), http.StatusCreated, &pr)
	mustDecode(t, f.call("PUT", "/api/nodes/"+n.ID+"/profile", map[string]any{"profile_id": pr.ID}), http.StatusOK, nil)
	breakProfiles(t, f)

	if rec := f.call("GET", "/api/nodes", nil); rec.Code != http.StatusInternalServerError {
		t.Errorf("list nodes = %d %s, want 500", rec.Code, rec.Body)
	}
	if rec := f.call("PUT", "/api/nodes/"+n.ID+"/profile", map[string]any{"profile_id": pr.ID}); rec.Code != http.StatusInternalServerError {
		t.Errorf("set node profile = %d %s, want 500", rec.Code, rec.Body)
	}
}
