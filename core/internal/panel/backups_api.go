package panel

import (
	"errors"
	"io/fs"
	"net/http"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/backup"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Error codes of the backup routes.
const (
	errBadBackupSetting   = "bad_backup_setting"
	errBackupsUnavailable = "backups_unavailable"
	errLowDiskSpace       = "low_disk_space"
)

// backupRoutes are the routes of Settings → Backups; owners only (see
// authz.BackupsManage).
func (p *Panel) backupRoutes() []route {
	owner := routeRule{perm: authz.BackupsManage, consoleOnly: true, panelOnly: true}
	return []route{
		get("/api/backups", p.handleListBackups, owner, "The backup schedule and the snapshots on disk").returns(backupsBody{}),
		put("/api/backups/settings", p.handlePutBackupSettings, owner, records("backup.settings_update", ""),
			"Change the backup schedule").accepts(backupSettingsBody{}).returns(backupSettingsBody{}),
		post("/api/backups", p.handleBackUpNow, owner, records("backup.create", "backup"), "Take a snapshot now").
			returns(backupFileBody{}).answers(http.StatusCreated),
		// A download hands out every secret the panel holds, so it is recorded.
		get("/api/backups/{name}", p.handleDownloadBackup, owner, "Download a snapshot").
			audited(records("backup.download", "backup")),
		del("/api/backups/{name}", p.handleDeleteBackup, owner, records("backup.delete", "backup"), "Delete a snapshot"),
	}
}

// backupSettingsBody is the schedule on GET /api/backups and PUT
// /api/backups/settings.
type backupSettingsBody struct {
	Enabled       bool `json:"enabled"`
	IntervalHours int  `json:"interval_hours"`
	Keep          int  `json:"keep"`
}

// backupFileBody is one snapshot; created_at is unix seconds.
type backupFileBody struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"created_at"`
}

func fileBody(f backup.File) backupFileBody {
	return backupFileBody{Name: f.Name, Size: f.Size, CreatedAt: f.CreatedAt.Unix()}
}

// backupsBody is GET /api/backups. Available is false when the panel has
// no backup directory, and so takes no snapshots.
type backupsBody struct {
	Available     bool               `json:"available"`
	Dir           string             `json:"dir,omitempty"`
	Settings      backupSettingsBody `json:"settings"`
	LastAttemptAt *int64             `json:"last_attempt_at,omitempty"`
	LastError     string             `json:"last_error,omitempty"`
	Snapshots     []backupFileBody   `json:"snapshots"`
}

func (p *Panel) handleListBackups(w http.ResponseWriter, r *http.Request) {
	b := p.backups()
	set, err := p.Store.GetBackupSettings(r.Context())
	if err != nil {
		p.fail(w, "read backup settings", err)
		return
	}
	out := backupsBody{Available: b.Available(), Settings: backupSettingsBody(set), Snapshots: []backupFileBody{}}
	if out.Available {
		out.Dir = b.Dir
		files, err := b.List()
		if err != nil {
			p.fail(w, "list backups", err)
			return
		}
		for _, f := range files {
			out.Snapshots = append(out.Snapshots, fileBody(f))
		}
	}
	if st := b.Status(); !st.LastAttempt.IsZero() {
		at := st.LastAttempt.Unix()
		out.LastAttemptAt, out.LastError = &at, st.LastError
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *Panel) handlePutBackupSettings(w http.ResponseWriter, r *http.Request) {
	var req backupSettingsBody
	if !readJSON(w, r, &req) {
		return
	}
	before, err := p.Store.GetBackupSettings(r.Context())
	if err != nil {
		p.fail(w, "read backup settings", err)
		return
	}
	err = p.Store.SetBackupSettings(r.Context(), store.BackupSettings(req))
	switch {
	case errors.Is(err, store.ErrBadBackupSetting):
		writeError(w, http.StatusBadRequest, errBadBackupSetting)
	case err != nil:
		p.fail(w, "set backup settings", err)
	default:
		c := changes{}
		c.add("enabled", before.Enabled, req.Enabled)
		c.add("interval_hours", before.IntervalHours, req.IntervalHours)
		c.add("keep", before.Keep, req.Keep)
		auditChanges(r, c)
		writeJSON(w, http.StatusOK, req)
	}
}

func (p *Panel) handleBackUpNow(w http.ResponseWriter, r *http.Request) {
	f, err := p.backups().BackUp(r.Context())
	switch {
	case errors.Is(err, backup.ErrUnavailable):
		writeError(w, http.StatusConflict, errBackupsUnavailable)
	case errors.Is(err, backup.ErrLowSpace):
		p.logger().Error("back up the panel", "err", err)
		writeError(w, http.StatusInsufficientStorage, errLowDiskSpace)
	case err != nil:
		p.fail(w, "back up the panel", err)
	default:
		auditTarget(r, "backup", f.Name, f.Name)
		writeJSON(w, http.StatusCreated, fileBody(f))
	}
}

// handleDownloadBackup sends a snapshot. It holds every sealed user key
// and password hash, so each download is audited.
func (p *Panel) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	f, err := p.backups().Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		p.fail(w, "open backup", err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		p.fail(w, "open backup", err)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func (p *Panel) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	err := p.backups().Delete(r.PathValue("name"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		w.WriteHeader(http.StatusNotFound)
	case err != nil:
		p.fail(w, "delete backup", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
