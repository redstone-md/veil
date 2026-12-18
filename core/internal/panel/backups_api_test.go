package panel

import (
	"net/http"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

type backupsView struct {
	Available bool `json:"available"`
	Settings  struct {
		Enabled       bool `json:"enabled"`
		IntervalHours int  `json:"interval_hours"`
		Keep          int  `json:"keep"`
	} `json:"settings"`
	Snapshots []struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	} `json:"snapshots"`
}

// An owner schedules, takes, downloads and deletes snapshots.
func TestOwnerManagesBackups(t *testing.T) {
	f := newAPIFixture(t)
	f.p.BackupDir = t.TempDir()
	f.login(t)
	var v backupsView
	mustDecode(t, f.call("GET", "/api/backups", nil), http.StatusOK, &v)
	if v.Settings.IntervalHours != 24 || v.Settings.Keep != 7 || !v.Settings.Enabled {
		t.Fatalf("default settings = %+v", v.Settings)
	}
	mustDecode(t, f.call("PUT", "/api/backups/settings", map[string]any{"enabled": true, "interval_hours": 0, "keep": 7}), http.StatusBadRequest, nil)
	mustDecode(t, f.call("PUT", "/api/backups/settings", map[string]any{"enabled": false, "interval_hours": 12, "keep": 3}), http.StatusOK, nil)

	var made struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	mustDecode(t, f.call("POST", "/api/backups", nil), http.StatusCreated, &made)
	mustDecode(t, f.call("GET", "/api/backups", nil), http.StatusOK, &v)
	if !v.Available || len(v.Snapshots) != 1 || v.Snapshots[0].Name != made.Name || v.Settings.Keep != 3 {
		t.Fatalf("backups = %+v, made %+v", v, made)
	}
	rec := f.call("GET", "/api/backups/"+made.Name, nil)
	if rec.Code != http.StatusOK || int64(rec.Body.Len()) != made.Size || rec.Header().Get("Content-Type") != "application/gzip" {
		t.Fatalf("download: %d, %d bytes, %q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Type"))
	}
	for _, name := range []string{"..%2Fpanel.db", "panel.db"} {
		if rec := f.call("GET", "/api/backups/"+name, nil); rec.Code != http.StatusNotFound {
			t.Errorf("download %s: %d, want 404", name, rec.Code)
		}
	}
	mustDecode(t, f.call("DELETE", "/api/backups/"+made.Name, nil), http.StatusNoContent, nil)
	mustDecode(t, f.call("GET", "/api/backups", nil), http.StatusOK, &v)
	if len(v.Snapshots) != 0 {
		t.Fatalf("after delete: %+v", v.Snapshots)
	}
}

// A panel given no backup directory takes no snapshots and says so.
func TestBackupsNeedADirectory(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var v backupsView
	mustDecode(t, f.call("GET", "/api/backups", nil), http.StatusOK, &v)
	if rec := f.call("POST", "/api/backups", nil); rec.Code != http.StatusConflict || v.Available {
		t.Fatalf("back up without a directory: %d, available %v", rec.Code, v.Available)
	}
}

// Backups are an owner's alone: an admin is refused, and no API token can
// reach them, not even an owner's.
func TestBackupsAreOwnerOnly(t *testing.T) {
	f := newAPIFixture(t)
	f.p.BackupDir = t.TempDir()
	f.login(t)
	admin := withCookie(f.signIn(t, "boss", authz.RoleAdmin))
	if rec := f.send("GET", "/api/backups", nil, admin); rec.Code != http.StatusForbidden {
		t.Fatalf("admin lists backups: %d, want 403", rec.Code)
	}
	mustDecode(t, f.call("POST", "/api/tokens", map[string]any{"name": "x", "scopes": []string{"backups:manage"}}), http.StatusBadRequest, nil)
	var created struct {
		Secret string `json:"secret"`
	}
	mustDecode(t, f.call("POST", "/api/tokens", map[string]any{"name": "all", "role": "owner"}), http.StatusCreated, &created)
	for _, c := range []struct{ method, path string }{{"GET", "/api/backups"}, {"POST", "/api/backups"}} {
		if rec := f.send(c.method, c.path, nil, withToken(created.Secret)); rec.Code != http.StatusForbidden {
			t.Errorf("owner token %s %s: %d, want 403", c.method, c.path, rec.Code)
		}
	}
}
