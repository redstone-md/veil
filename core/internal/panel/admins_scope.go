package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// errBadGrant: an admin needs a panel-wide role or workspace roles, not
// both, each workspace once.
const errBadGrant = "bad_grant"

// grantView is a role an admin holds in one workspace.
type grantView struct {
	Workspace string     `json:"workspace"`
	Role      authz.Role `json:"role"`
}

func toGrantViews(grants []store.WorkspaceGrant) []grantView {
	out := make([]grantView, 0, len(grants))
	for _, g := range grants {
		out = append(out, grantView{g.Workspace, g.Role})
	}
	return out
}

// adminVisible reports whether pr may see and manage admin a: a panel-wide
// principal any admin, a workspace admin only admins whose every role lies
// in workspaces where they manage admins. Panel-wide admins stay out of a
// workspace admin's sight.
func adminVisible(pr principal, a store.Admin) bool {
	if !pr.scoped() {
		return true
	}
	return a.Role == "" && len(a.Grants) > 0 && grantsWithin(a.Grants, pr.scope(authz.AdminsManage))
}

// checkGrants turns requested workspace roles into grants the caller may
// give: in workspaces where they manage admins, and no more than they hold
// there themselves. Otherwise it has answered: 400 for an unknown role or
// a repeated workspace, or a workspace a workspace admin does not see, and
// 403 for one they may not grant in.
func checkGrants(w http.ResponseWriter, r *http.Request, asked []grantView) ([]store.WorkspaceGrant, bool) {
	pr := principalFrom(r.Context())
	seen := map[string]bool{}
	out := make([]store.WorkspaceGrant, 0, len(asked))
	for _, g := range asked {
		mine := pr.permsIn(g.Workspace)
		switch {
		case !g.Role.ValidInWorkspace():
			writeError(w, http.StatusBadRequest, errBadRole)
			return nil, false
		case g.Workspace == "" || seen[g.Workspace]:
			writeError(w, http.StatusBadRequest, errBadGrant)
			return nil, false
		case pr.scoped() && len(mine) == 0:
			writeError(w, http.StatusBadRequest, errUnknownWorkspace)
			return nil, false
		case !mine.Has(authz.AdminsManage) || !mine.Covers(g.Role.WorkspacePermissions()):
			forbid(w)
			return nil, false
		}
		seen[g.Workspace] = true
		out = append(out, store.WorkspaceGrant{Workspace: g.Workspace, Role: g.Role})
	}
	return out, true
}

// adminAccessOK reports whether a write of an admin's access went through;
// otherwise it has answered.
func (p *Panel) adminAccessOK(w http.ResponseWriter, op string, err error) bool {
	switch {
	case errors.Is(err, store.ErrBadGrant):
		writeError(w, http.StatusBadRequest, errBadGrant)
	case errors.Is(err, store.ErrUnknownWorkspace):
		writeError(w, http.StatusBadRequest, errUnknownWorkspace)
	default:
		return p.adminWriteOK(w, op, err)
	}
	return false
}

// visibleAdmins maps the usernames pr may see to true.
func (p *Panel) visibleAdmins(ctx context.Context, pr principal) (map[string]bool, error) {
	list, err := p.Store.ListAdmins(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{pr.Admin: true}
	for _, a := range list {
		if adminVisible(pr, a) {
			out[a.Username] = true
		}
	}
	return out, nil
}

// checkAccess checks the access asked for an admin: a panel-wide role, or
// roles in workspaces, exactly one of the two. Only a panel-wide caller
// gives a panel-wide role, and only one who manages owners gives owner.
// Otherwise it has answered.
func (p *Panel) checkAccess(w http.ResponseWriter, r *http.Request, role *authz.Role, asked []grantView) ([]store.WorkspaceGrant, bool) {
	switch {
	case *role != "" && len(asked) > 0:
		writeError(w, http.StatusBadRequest, errBadGrant)
		return nil, false
	case *role == "" && len(asked) == 0, *role != "" && !role.Valid():
		writeError(w, http.StatusBadRequest, errBadRole)
		return nil, false
	case *role != "" && principalFrom(r.Context()).scoped():
		forbid(w)
		return nil, false
	case *role == authz.RoleOwner && !can(w, r, authz.OwnersManage):
		return nil, false
	case *role != "":
		return nil, true
	}
	return checkGrants(w, r, asked)
}

// auditLoginWorkspace records the sign-in of an admin who works in one
// workspace in that workspace, so its admins see it.
func (p *Panel) auditLoginWorkspace(r *http.Request, a store.Admin) error {
	if a.Role != "" {
		return nil
	}
	grants, err := p.Store.AdminGrants(r.Context(), a.Username)
	if err != nil {
		return fmt.Errorf("workspace roles of %s: %w", a.Username, err)
	}
	if len(grants) == 1 {
		auditWorkspace(r, grants[0].Workspace)
	}
	return nil
}

// auditGrants adds an admin's workspace roles to the audit detail and,
// when they lie in one workspace, files the entry there.
func auditGrants(r *http.Request, grants []store.WorkspaceGrant) {
	if len(grants) == 0 {
		return
	}
	auditDetail(r, "workspaces", toGrantViews(grants))
	if len(grants) == 1 {
		auditWorkspace(r, grants[0].Workspace)
	}
}
