package panel

import (
	"errors"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

type meView struct {
	Username    string             `json:"username"`
	Role        authz.Role         `json:"role"` // "" for a workspace admin
	Permissions []authz.Permission `json:"permissions"`
	Token       *tokenRef          `json:"token,omitempty"` // set when called with an API token
	// Workspaces are the ones the caller works in: every workspace for a
	// panel-wide admin, else theirs with their role there. The console
	// shows workspace controls only when there are several.
	Workspaces []meWorkspace `json:"workspaces"`
	// WorkspaceAdmin is set for an admin who holds roles in workspaces
	// rather than across the panel.
	WorkspaceAdmin bool `json:"workspace_admin"`
	// EnrollmentRequired: the session may only set up a second factor,
	// which the panel requires (see ADR-0010).
	EnrollmentRequired bool `json:"enrollment_required"`
}

type meWorkspace struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Role        authz.Role         `json:"role,omitempty"`
	Permissions []authz.Permission `json:"permissions,omitempty"`
}

type tokenRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// handleMe answers who the caller is and what they may do. The console
// hides what the permissions do not cover.
func (p *Panel) handleMe(w http.ResponseWriter, r *http.Request) {
	pr := principalFrom(r.Context())
	me := meView{Username: pr.Admin, Role: pr.Role, Permissions: pr.Perms.List(), WorkspaceAdmin: pr.scoped(),
		Workspaces: []meWorkspace{}, EnrollmentRequired: pr.stage == store.StageEnroll}
	if pr.viaToken() {
		me.Token = &tokenRef{pr.TokenID, pr.TokenName}
	}
	list, err := p.Store.ListWorkspaces(r.Context(), pr.visible(), p.now())
	if err != nil {
		p.fail(w, "list workspaces", err)
		return
	}
	roles := map[string]authz.Role{}
	if pr.scoped() {
		grants, err := p.Store.AdminGrants(r.Context(), pr.Admin)
		if err != nil {
			p.fail(w, "admin grants", err)
			return
		}
		for _, g := range grants {
			roles[g.Workspace] = g.Role
		}
	}
	for _, ws := range list {
		v := meWorkspace{ID: ws.ID, Name: ws.Name, Role: roles[ws.ID]}
		if pr.scoped() {
			v.Permissions = pr.permsIn(ws.ID).List()
		}
		me.Workspaces = append(me.Workspaces, v)
	}
	writeJSON(w, http.StatusOK, me)
}

// handleChangeOwnPassword sets the caller's password after checking the
// current one, and signs out their other sessions.
func (p *Panel) handleChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.New) < store.MinPasswordLength {
		writeError(w, http.StatusBadRequest, errBadPassword)
		return
	}
	pr := principalFrom(r.Context())
	auditTarget(r, "admin", pr.Admin, "")
	_, err := p.verifyPassword(r.Context(), pr.Admin, req.Current)
	switch {
	case errors.Is(err, store.ErrBadCredentials):
		auditEvent(r, "admin.password_change_failed")
		time.Sleep(failedLoginDelay) // the same pace as a failed sign-in
		writeError(w, http.StatusBadRequest, errWrongPassword)
		return
	case r.Context().Err() != nil:
		return
	case err != nil:
		p.fail(w, "verify admin", err)
		return
	}
	if !p.storeOK(w, "set admin password", p.Store.SetAdminPassword(r.Context(), pr.Admin, req.New)) {
		return
	}
	if !p.storeOK(w, "revoke sessions", p.Store.RevokeSessions(r.Context(), pr.Admin, pr.session)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type roleView struct {
	Role        authz.Role         `json:"role"`
	Permissions []authz.Permission `json:"permissions"`
}

// handleRoles answers the permission matrix, so the console shows the
// rules the API enforces rather than a copy of them.
func (p *Panel) handleRoles(w http.ResponseWriter, _ *http.Request) {
	roles := make([]roleView, 0, len(authz.Roles))
	for _, role := range authz.Roles {
		roles = append(roles, roleView{role, role.Permissions().List()})
	}
	var grantable []authz.Permission
	for _, perm := range authz.All {
		if perm.TokenGrantable() {
			grantable = append(grantable, perm)
		}
	}
	inWorkspace := make([]roleView, 0, len(authz.WorkspaceRoles))
	for _, role := range authz.WorkspaceRoles {
		inWorkspace = append(inWorkspace, roleView{role, role.WorkspacePermissions().List()})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"permissions": authz.All, "roles": roles, "token_permissions": grantable, "workspace_roles": inWorkspace,
	})
}
