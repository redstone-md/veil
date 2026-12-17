package panel

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Error codes of the workspace endpoints and of the quotas they set.
const (
	errBadWorkspaceName   = "bad_workspace_name"
	errDuplicateWorkspace = "duplicate_workspace"
	errBadQuotaValue      = "bad_workspace_quota"
	errWorkspaceNotEmpty  = "workspace_not_empty"
	errDefaultWorkspace   = "default_workspace"
	errQuotaUsers         = "workspace_user_limit"
	errQuotaTraffic       = "workspace_traffic_limit"
	errQuotaDevices       = "workspace_device_limit"
	errQuotaGroups        = "workspace_group_limit"
)

const maxWorkspaceName = 64

// quotaView is a workspace's limits; null is no limit.
type quotaView struct {
	MaxUsers        *int   `json:"max_users"`
	MaxTrafficBytes *int64 `json:"max_traffic_bytes"` // per UTC month
	MaxDeviceLimit  *int   `json:"max_device_limit"`
	MaxGroups       *int   `json:"max_groups"`
}

type workspaceView struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt int64     `json:"created_at"`
	Quota     quotaView `json:"quota"`
	Usage     struct {
		Users        int   `json:"users"`
		Groups       int   `json:"groups"`
		TrafficBytes int64 `json:"traffic_bytes"` // this UTC month
	} `json:"usage"`
}

func toWorkspaceView(ws store.Workspace) workspaceView {
	q := ws.Quota
	v := workspaceView{ID: ws.ID, Name: ws.Name, CreatedAt: ws.CreatedAt.Unix(),
		Quota: quotaView{q.MaxUsers, q.MaxTrafficBytes, q.MaxDeviceLimit, q.MaxGroups}}
	v.Usage.Users, v.Usage.Groups, v.Usage.TrafficBytes = ws.Usage.Users, ws.Usage.Groups, ws.Usage.TrafficBytes
	return v
}

func (q quotaView) quota() store.WorkspaceQuota {
	return store.WorkspaceQuota{MaxUsers: q.MaxUsers, MaxTrafficBytes: q.MaxTrafficBytes, MaxDeviceLimit: q.MaxDeviceLimit, MaxGroups: q.MaxGroups}
}

// handleListWorkspaces answers the workspaces the caller works in, with
// their quotas and what they hold: every one for a panel-wide admin.
func (p *Panel) handleListWorkspaces(w http.ResponseWriter, r *http.Request) {
	list, err := p.Store.ListWorkspaces(r.Context(), principalFrom(r.Context()).visible(), p.now())
	if err != nil {
		p.fail(w, "list workspaces", err)
		return
	}
	out := make([]workspaceView, 0, len(list))
	for _, ws := range list {
		out = append(out, toWorkspaceView(ws))
	}
	writeJSON(w, http.StatusOK, out)
}

// workspaceName trims name and answers 400 when it is empty or too long.
func workspaceName(w http.ResponseWriter, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxWorkspaceName {
		writeError(w, http.StatusBadRequest, errBadWorkspaceName)
		return "", false
	}
	return name, true
}

// workspaceWriteOK reports whether a workspace write went through;
// otherwise it has answered.
func (p *Panel) workspaceWriteOK(w http.ResponseWriter, op string, err error) bool {
	switch {
	case errors.Is(err, store.ErrDuplicateName):
		writeError(w, http.StatusConflict, errDuplicateWorkspace)
	case errors.Is(err, store.ErrBadQuota):
		writeError(w, http.StatusBadRequest, errBadQuotaValue)
	case errors.Is(err, store.ErrWorkspaceNotEmpty):
		writeError(w, http.StatusConflict, errWorkspaceNotEmpty)
	case errors.Is(err, store.ErrDefaultWorkspace):
		writeError(w, http.StatusConflict, errDefaultWorkspace)
	default:
		return p.storeOK(w, op, err)
	}
	return false
}

func (p *Panel) handleCreateWorkspace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string    `json:"name"`
		Quota quotaView `json:"quota"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	name, ok := workspaceName(w, req.Name)
	if !ok {
		return
	}
	ws, err := p.Store.CreateWorkspace(r.Context(), name, req.Quota.quota(), p.now())
	if !p.workspaceWriteOK(w, "create workspace", err) {
		return
	}
	auditTarget(r, "workspace", ws.ID, ws.Name)
	auditWorkspace(r, ws.ID)
	auditDetail(r, "quota", req.Quota)
	writeJSON(w, http.StatusCreated, toWorkspaceView(ws))
}

// handlePatchWorkspace renames a workspace or replaces its quota: a quota
// sent replaces all four limits, null removing one.
func (p *Panel) handlePatchWorkspace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  *string    `json:"name"`
		Quota *quotaView `json:"quota"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	var name string
	if req.Name != nil {
		var ok bool
		if name, ok = workspaceName(w, *req.Name); !ok {
			return
		}
	}
	c := changes{}
	ws, err := p.Store.UpdateWorkspace(r.Context(), r.PathValue("id"), p.now(), func(ws *store.Workspace) {
		if req.Name != nil {
			c.add("name", ws.Name, name)
			ws.Name = name
		}
		if req.Quota != nil {
			old := ws.Quota
			c.add("quota", quotaView{old.MaxUsers, old.MaxTrafficBytes, old.MaxDeviceLimit, old.MaxGroups}, *req.Quota)
			ws.Quota = req.Quota.quota()
		}
	})
	if !p.workspaceWriteOK(w, "update workspace", err) {
		return
	}
	auditTarget(r, "workspace", ws.ID, ws.Name)
	auditWorkspace(r, ws.ID)
	auditChanges(r, c)
	writeJSON(w, http.StatusOK, toWorkspaceView(ws))
}

func (p *Panel) handleDeleteWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if ws, err := p.Store.GetWorkspace(r.Context(), id, p.now()); err == nil {
		auditTarget(r, "workspace", id, ws.Name)
	}
	if p.workspaceWriteOK(w, "delete workspace", p.Store.DeleteWorkspace(r.Context(), id)) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// quotaErrCode maps a store quota refusal to its API error code and
// status, or "" for any other error.
func quotaErrCode(err error) (string, int) {
	switch {
	case errors.Is(err, store.ErrQuotaUsers):
		return errQuotaUsers, http.StatusConflict
	case errors.Is(err, store.ErrQuotaTraffic):
		return errQuotaTraffic, http.StatusConflict
	case errors.Is(err, store.ErrQuotaGroups):
		return errQuotaGroups, http.StatusConflict
	case errors.Is(err, store.ErrQuotaDevices):
		return errQuotaDevices, http.StatusBadRequest
	case errors.Is(err, store.ErrGroupWorkspace):
		return errUnknownGroup, http.StatusBadRequest
	case errors.Is(err, store.ErrNoWorkspaceGroup):
		return errGroupRequired, http.StatusBadRequest
	case errors.Is(err, store.ErrUnknownWorkspace):
		return errUnknownWorkspace, http.StatusBadRequest
	}
	return "", 0
}
