package panel

import (
	"errors"
	"net/http"
	"regexp"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Error codes of the admin endpoints; the console maps them to messages.
const (
	errBadUsername    = "bad_username"
	errBadPassword    = "bad_password"
	errBadRole        = "bad_role"
	errSelf           = "self"
	errLastOwner      = "last_owner"
	errDuplicateAdmin = "duplicate_admin"
	errWrongPassword  = "wrong_password"
)

// usernamePattern is what the console accepts as a new admin's username:
// something that reads well in an audit trail and a URL path.
var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$`)

type adminView struct {
	Username   string      `json:"username"`
	Role       authz.Role  `json:"role"` // "" for a workspace admin
	Workspaces []grantView `json:"workspaces"`
	Disabled   bool        `json:"disabled"`
	CreatedAt  int64       `json:"created_at"`
	LastLogin  *int64      `json:"last_login,omitempty"`
	// TOTP and Passkeys are the admin's second factors, in the list.
	TOTP     bool `json:"totp"`
	Passkeys int  `json:"passkeys"`
}

func toAdminView(a store.Admin) adminView {
	return adminView{Username: a.Username, Role: a.Role, Workspaces: toGrantViews(a.Grants), Disabled: a.Disabled,
		CreatedAt: a.CreatedAt.Unix(), LastLogin: unixPtr(a.LastLogin)}
}

// oneTimePasswordSize is the size of a random password for an admin to
// sign in with once and then change: 120 bits, 20 URL-safe characters.
const oneTimePasswordSize = 15

// passwordOrGenerated returns pw when it is long enough, a fresh one-time
// password (and generated true) when it is empty, or answers 400.
func (p *Panel) passwordOrGenerated(w http.ResponseWriter, pw string) (string, bool, bool) {
	if pw != "" {
		if len(pw) < store.MinPasswordLength {
			writeError(w, http.StatusBadRequest, errBadPassword)
			return "", false, false
		}
		return pw, false, true
	}
	pw, err := randomToken(oneTimePasswordSize)
	if err != nil {
		p.fail(w, "generate password", err)
		return "", false, false
	}
	return pw, true, true
}

// passwordAnswer carries a generated password, which is shown once.
type passwordAnswer struct {
	Admin    *adminView `json:"admin,omitempty"`
	Password string     `json:"password,omitempty"`
}

func (p *Panel) handleListAdmins(w http.ResponseWriter, r *http.Request) {
	list, err := p.Store.ListAdmins(r.Context())
	if err != nil {
		p.fail(w, "list admins", err)
		return
	}
	factors, err := p.Store.SecondFactors(r.Context())
	if err != nil {
		p.fail(w, "list second factors", err)
		return
	}
	pr := principalFrom(r.Context())
	out := make([]adminView, 0, len(list))
	for _, a := range list {
		if adminVisible(pr, a) || a.Username == pr.Admin {
			v := toAdminView(a)
			v.TOTP, v.Passkeys = factors[a.Username].TOTP, factors[a.Username].Passkeys
			out = append(out, v)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// adminRequest is the body of POST /api/admins.
type adminRequest struct {
	Username   string      `json:"username"`
	Password   string      `json:"password"`   // empty: generate a one-time password
	Role       authz.Role  `json:"role"`       // a panel-wide role, or
	Workspaces []grantView `json:"workspaces"` // roles in workspaces
}

func (p *Panel) handleCreateAdmin(w http.ResponseWriter, r *http.Request) {
	var req adminRequest
	if !readJSON(w, r, &req) {
		return
	}
	if !usernamePattern.MatchString(req.Username) {
		writeError(w, http.StatusBadRequest, errBadUsername)
		return
	}
	grants, ok := p.checkAccess(w, r, &req.Role, req.Workspaces)
	if !ok {
		return
	}
	pw, generated, ok := p.passwordOrGenerated(w, req.Password)
	if !ok {
		return
	}
	err := p.Store.CreateAdmin(r.Context(), req.Username, pw, req.Role, grants...)
	if errors.Is(err, store.ErrDuplicateName) {
		writeError(w, http.StatusConflict, errDuplicateAdmin)
		return
	}
	if !p.adminAccessOK(w, "create admin", err) {
		return
	}
	a, err := p.Store.GetAdmin(r.Context(), req.Username)
	if !p.storeOK(w, "get admin", err) {
		return
	}
	auditTarget(r, "admin", a.Username, "")
	auditDetail(r, "role", a.Role)
	auditGrants(r, a.Grants)
	auditDetail(r, "one_time_password", generated)
	view := toAdminView(a)
	ans := passwordAnswer{Admin: &view}
	if generated {
		ans.Password = pw
	}
	writeJSON(w, http.StatusCreated, ans)
}

// target loads the admin a request names in its path and checks the caller
// may act on them: not on themselves, on an owner only with owners:manage,
// and, for a workspace admin, only on an admin they can see (404
// otherwise). Otherwise it has answered.
func (p *Panel) target(w http.ResponseWriter, r *http.Request) (store.Admin, bool) {
	name := r.PathValue("username")
	if name == principalFrom(r.Context()).Admin {
		writeError(w, http.StatusBadRequest, errSelf)
		return store.Admin{}, false
	}
	a, err := p.Store.GetAdmin(r.Context(), name)
	if err == nil && !adminVisible(principalFrom(r.Context()), a) {
		err = store.ErrNotFound
	}
	if !p.storeOK(w, "get admin", err) {
		return store.Admin{}, false
	}
	if a.Role == authz.RoleOwner && !can(w, r, authz.OwnersManage) {
		return store.Admin{}, false
	}
	return a, true
}

// adminWriteOK reports whether an admin change went through; otherwise it
// has answered, 409 for one that would leave no owner, or, while password
// sign-in is off, no owner who can sign in.
func (p *Panel) adminWriteOK(w http.ResponseWriter, op string, err error) bool {
	switch {
	case errors.Is(err, store.ErrLastOwner):
		writeError(w, http.StatusConflict, errLastOwner)
	case errors.Is(err, store.ErrNoOwnerSignIn):
		writeError(w, http.StatusConflict, errNoOwnerSignIn)
	default:
		return p.storeOK(w, op, err)
	}
	return false
}

// adminPatch is the body of PATCH /api/admins/{username}.
type adminPatch struct {
	Role       *authz.Role  `json:"role"`       // a panel-wide role, replacing workspace roles
	Workspaces *[]grantView `json:"workspaces"` // workspace roles, replacing a panel-wide role
	Disabled   *bool        `json:"disabled"`
}

func (p *Panel) handlePatchAdmin(w http.ResponseWriter, r *http.Request) {
	var req adminPatch
	if !readJSON(w, r, &req) {
		return
	}
	var (
		grants   []store.WorkspaceGrant
		newRole  authz.Role
		ok       bool
		changing = req.Role != nil || req.Workspaces != nil
	)
	if changing {
		if req.Role != nil {
			newRole = *req.Role
		}
		var asked []grantView
		if req.Workspaces != nil {
			asked = *req.Workspaces
		}
		if grants, ok = p.checkAccess(w, r, &newRole, asked); !ok {
			return
		}
	}
	t, ok := p.target(w, r)
	if !ok {
		return
	}
	guard, err := p.passwordlessGuard(r.Context())
	if err != nil {
		p.fail(w, "read sign-in settings", err)
		return
	}
	a, err := p.Store.UpdateAdmin(r.Context(), t.Username, guard, func(a *store.Admin) {
		if changing {
			a.Role, a.Grants = newRole, grants
		}
		if req.Disabled != nil {
			a.Disabled = *req.Disabled
		}
	})
	if !p.adminAccessOK(w, "update admin", err) {
		return
	}
	c := changes{}
	c.add("role", t.Role, a.Role)
	c.add("workspaces", toGrantViews(t.Grants), toGrantViews(a.Grants))
	c.add("disabled", t.Disabled, a.Disabled)
	auditGrants(r, a.Grants)
	auditChanges(r, c)
	// A session holds the role it signed in with, so any change ends them.
	if !p.storeOK(w, "revoke sessions", p.Store.RevokeSessions(r.Context(), a.Username, "")) {
		return
	}
	writeJSON(w, http.StatusOK, toAdminView(a))
}

// passwordRequest is the body of POST /api/admins/{username}/password.
type passwordRequest struct {
	Password string `json:"password"` // empty: generate a one-time password
}

func (p *Panel) handleResetAdminPassword(w http.ResponseWriter, r *http.Request) {
	var req passwordRequest
	if !readJSON(w, r, &req) {
		return
	}
	t, ok := p.target(w, r)
	if !ok {
		return
	}
	pw, generated, ok := p.passwordOrGenerated(w, req.Password)
	if !ok {
		return
	}
	if !p.storeOK(w, "set admin password", p.Store.SetAdminPassword(r.Context(), t.Username, pw)) {
		return
	}
	if !p.storeOK(w, "revoke sessions", p.Store.RevokeSessions(r.Context(), t.Username, "")) {
		return
	}
	auditDetail(r, "one_time_password", generated)
	var ans passwordAnswer
	if generated {
		ans.Password = pw
	}
	writeJSON(w, http.StatusOK, ans)
}

func (p *Panel) handleDeleteAdmin(w http.ResponseWriter, r *http.Request) {
	t, ok := p.target(w, r)
	if !ok {
		return
	}
	guard, err := p.passwordlessGuard(r.Context())
	if err != nil {
		p.fail(w, "read sign-in settings", err)
		return
	}
	if !p.adminWriteOK(w, "delete admin", p.Store.DeleteAdmin(r.Context(), t.Username, guard)) {
		return
	}
	auditDetail(r, "role", t.Role)
	if !p.storeOK(w, "revoke sessions", p.Store.RevokeSessions(r.Context(), t.Username, "")) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
