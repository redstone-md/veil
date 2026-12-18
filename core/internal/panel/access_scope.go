package panel

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Workspace scope (ADR-0009). A panel-wide principal acts on every
// workspace; a workspace admin only on theirs, with the permissions of
// their role in each. Lists ask the store for the principal's scope of the
// route's read permission; routes that name an object get guardObject.

// Error codes of the workspace checks.
const (
	errUnknownWorkspace  = "unknown_workspace"
	errWorkspaceRequired = "workspace_required"
)

// newPrincipal works out what admin may do from their panel-wide role, or,
// when it is "", their workspace roles. keep, when not nil, limits every
// permission further (an API token's scopes).
func newPrincipal(admin string, role authz.Role, grants []store.WorkspaceGrant, keep func(authz.Permission) bool) principal {
	filter := func(s authz.Set) authz.Set {
		out := authz.Set{}
		for p := range s {
			if keep == nil || keep(p) {
				out[p] = true
			}
		}
		return out
	}
	pr := principal{Admin: admin, Role: role}
	if role != "" {
		pr.Perms = filter(role.Permissions())
		return pr
	}
	pr.Perms, pr.Grants = authz.Set{}, map[string]authz.Set{}
	for _, g := range grants {
		perms := filter(g.Role.WorkspacePermissions())
		pr.Grants[g.Workspace] = perms
		for p := range perms {
			pr.Perms[p] = true
		}
	}
	return pr
}

// scoped reports whether pr is a workspace admin, or acts for one.
func (pr principal) scoped() bool { return pr.Grants != nil }

// permsIn returns what pr may do in workspace ws; "" is the panel itself,
// where a workspace admin may do nothing.
func (pr principal) permsIn(ws string) authz.Set {
	if !pr.scoped() {
		return pr.Perms
	}
	return pr.Grants[ws]
}

// scope returns the workspaces in which pr holds perm.
func (pr principal) scope(perm authz.Permission) store.Scope {
	if !pr.scoped() {
		return store.AllWorkspaces()
	}
	var ids []string
	for ws, perms := range pr.Grants {
		if perms.Has(perm) {
			ids = append(ids, ws)
		}
	}
	return store.InWorkspaces(ids...)
}

// visible returns the workspaces in which pr holds any permission.
func (pr principal) visible() store.Scope {
	if !pr.scoped() {
		return store.AllWorkspaces()
	}
	ids := make([]string, 0, len(pr.Grants))
	for ws, perms := range pr.Grants {
		if len(perms) > 0 {
			ids = append(ids, ws)
		}
	}
	return store.InWorkspaces(ids...)
}

// home returns the one workspace of a workspace admin who has exactly one,
// else "". Their requests that name no workspace are recorded in it.
func (pr principal) home() string {
	if ids := pr.visible().IDs(); pr.scoped() && len(ids) == 1 {
		return ids[0]
	}
	return ""
}

// listScope is the scope a list route reads: the principal's for perm,
// narrowed to the ?workspace= the console's switcher sends.
func listScope(r *http.Request, perm authz.Permission) store.Scope {
	sc := principalFrom(r.Context()).scope(perm)
	if ws := r.URL.Query().Get("workspace"); ws != "" {
		sc = sc.Narrow(ws)
	}
	return sc
}

type objectKey struct{}

// guardedObject is what guardObject found out about the object a request
// names: its workspace, and the scope in which the principal holds the
// route's permission.
type guardedObject struct {
	workspace string
	scope     store.Scope
}

// objectWorkspace returns the workspace of the object the request's route
// names, when guardObject looked it up.
func objectWorkspace(ctx context.Context) (string, bool) {
	o, ok := ctx.Value(objectKey{}).(guardedObject)
	return o.workspace, ok
}

// objectScope is the scope the handler of an object route passes to the
// store: where the principal holds the route's permission. guardObject
// has checked the object's workspace; the store checks it again. Without
// one (an unknown ID) the scope is empty, so the store answers ErrNotFound.
func objectScope(r *http.Request) store.Scope {
	o, _ := r.Context().Value(objectKey{}).(guardedObject)
	return o.scope
}

// guardObject wraps the handler of a route whose rule names an object
// kind: it finds the workspace of the object in the {id} path value and
// lets the request through only when the principal holds the route's
// permission there. A workspace admin gets 404 for an object outside
// their workspaces, so its existence stays hidden, and 403 for one inside
// that their role does not cover. The workspace goes in the audit entry.
func (p *Panel) guardObject(rule routeRule, h http.HandlerFunc) http.HandlerFunc {
	if rule.object == "" {
		return h
	}
	return func(w http.ResponseWriter, r *http.Request) {
		pr := principalFrom(r.Context())
		ws, err := p.Store.ObjectWorkspace(r.Context(), rule.object, r.PathValue("id"))
		switch {
		case errors.Is(err, store.ErrNotFound) && !pr.scoped():
			h(w, r) // the handler answers an unknown ID as it always has
			return
		case errors.Is(err, store.ErrNotFound) || (err == nil && len(pr.permsIn(ws)) == 0):
			w.WriteHeader(http.StatusNotFound)
			return
		case err != nil:
			p.fail(w, "object workspace", err)
			return
		}
		auditWorkspace(r, ws)
		if !pr.permsIn(ws).Has(rule.perm) {
			forbid(w)
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), objectKey{}, guardedObject{ws, pr.scope(rule.perm)})))
	}
}

// newObjectWorkspace picks the workspace a new user, group or channel goes
// into: the one asked for, or else the caller's only workspace, or the
// default workspace for a panel-wide caller. It answers 400 for an unknown
// workspace, 403 when the caller lacks perm there, and records the
// workspace in the audit entry. A workspace admin with several workspaces
// must name one.
func (p *Panel) newObjectWorkspace(w http.ResponseWriter, r *http.Request, asked string, perm authz.Permission) (string, bool) {
	pr := principalFrom(r.Context())
	ws := asked
	if ws == "" && pr.scoped() {
		ids := pr.scope(perm).IDs()
		if len(ids) != 1 {
			writeError(w, http.StatusBadRequest, errWorkspaceRequired)
			return "", false
		}
		ws = ids[0]
	}
	if ws == "" {
		ws = store.DefaultWorkspace
	}
	if !pr.permsIn(ws).Has(perm) {
		if pr.scoped() && len(pr.permsIn(ws)) == 0 {
			writeError(w, http.StatusBadRequest, errUnknownWorkspace)
		} else {
			forbid(w)
		}
		return "", false
	}
	if !pr.scoped() {
		if _, err := p.Store.GetWorkspace(r.Context(), ws, p.now()); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, errUnknownWorkspace)
			return "", false
		} else if err != nil {
			p.fail(w, "get workspace", err)
			return "", false
		}
	}
	auditWorkspace(r, ws)
	return ws, true
}

// grantsWithin reports whether every workspace of grants is in sc.
func grantsWithin(grants []store.WorkspaceGrant, sc store.Scope) bool {
	return !slices.ContainsFunc(grants, func(g store.WorkspaceGrant) bool { return !sc.Contains(g.Workspace) })
}
