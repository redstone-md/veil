package panel

import (
	"crypto/rand"
	"encoding/base64"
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
	Username  string     `json:"username"`
	Role      authz.Role `json:"role"`
	Disabled  bool       `json:"disabled"`
	CreatedAt int64      `json:"created_at"`
	LastLogin *int64     `json:"last_login,omitempty"`
}

func toAdminView(a store.Admin) adminView {
	return adminView{a.Username, a.Role, a.Disabled, a.CreatedAt.Unix(), unixPtr(a.LastLogin)}
}

// oneTimePassword returns a random password for an admin to sign in with
// once and then change: 120 bits as 20 URL-safe characters.
func oneTimePassword() (string, error) {
	var b [15]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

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
	pw, err := oneTimePassword()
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
	out := make([]adminView, 0, len(list))
	for _, a := range list {
		out = append(out, toAdminView(a))
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *Panel) handleCreateAdmin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string     `json:"username"`
		Password string     `json:"password"` // empty: generate a one-time password
		Role     authz.Role `json:"role"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	switch {
	case !usernamePattern.MatchString(req.Username):
		writeError(w, http.StatusBadRequest, errBadUsername)
		return
	case !req.Role.Valid():
		writeError(w, http.StatusBadRequest, errBadRole)
		return
	case req.Role == authz.RoleOwner && !can(w, r, authz.OwnersManage):
		return
	}
	pw, generated, ok := p.passwordOrGenerated(w, req.Password)
	if !ok {
		return
	}
	err := p.Store.CreateAdmin(r.Context(), req.Username, pw, req.Role)
	if errors.Is(err, store.ErrDuplicateName) {
		writeError(w, http.StatusConflict, errDuplicateAdmin)
		return
	}
	if !p.storeOK(w, "create admin", err) {
		return
	}
	a, err := p.Store.GetAdmin(r.Context(), req.Username)
	if !p.storeOK(w, "get admin", err) {
		return
	}
	auditTarget(r, "admin", a.Username, "")
	auditDetail(r, "role", a.Role)
	auditDetail(r, "one_time_password", generated)
	view := toAdminView(a)
	ans := passwordAnswer{Admin: &view}
	if generated {
		ans.Password = pw
	}
	writeJSON(w, http.StatusCreated, ans)
}

// target loads the admin a request names in its path and checks the caller
// may act on them: not on themselves, and on an owner only with
// owners:manage. Otherwise it has answered.
func (p *Panel) target(w http.ResponseWriter, r *http.Request) (store.Admin, bool) {
	name := r.PathValue("username")
	if name == principalFrom(r.Context()).Admin {
		writeError(w, http.StatusBadRequest, errSelf)
		return store.Admin{}, false
	}
	a, err := p.Store.GetAdmin(r.Context(), name)
	if !p.storeOK(w, "get admin", err) {
		return store.Admin{}, false
	}
	if a.Role == authz.RoleOwner && !can(w, r, authz.OwnersManage) {
		return store.Admin{}, false
	}
	return a, true
}

// adminWriteOK reports whether an admin change went through; otherwise it
// has answered, 409 for one that would leave no owner.
func (p *Panel) adminWriteOK(w http.ResponseWriter, op string, err error) bool {
	if errors.Is(err, store.ErrLastOwner) {
		writeError(w, http.StatusConflict, errLastOwner)
		return false
	}
	return p.storeOK(w, op, err)
}

func (p *Panel) handlePatchAdmin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role     *authz.Role `json:"role"`
		Disabled *bool       `json:"disabled"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Role != nil && !req.Role.Valid() {
		writeError(w, http.StatusBadRequest, errBadRole)
		return
	}
	if req.Role != nil && *req.Role == authz.RoleOwner && !can(w, r, authz.OwnersManage) {
		return
	}
	t, ok := p.target(w, r)
	if !ok {
		return
	}
	a, err := p.Store.UpdateAdmin(r.Context(), t.Username, func(a *store.Admin) {
		if req.Role != nil {
			a.Role = *req.Role
		}
		if req.Disabled != nil {
			a.Disabled = *req.Disabled
		}
	})
	if !p.adminWriteOK(w, "update admin", err) {
		return
	}
	c := changes{}
	c.add("role", t.Role, a.Role)
	c.add("disabled", t.Disabled, a.Disabled)
	auditChanges(r, c)
	// A session holds the role it signed in with, so any change ends them.
	if !p.storeOK(w, "revoke sessions", p.Store.RevokeSessions(r.Context(), a.Username, "")) {
		return
	}
	writeJSON(w, http.StatusOK, toAdminView(a))
}

func (p *Panel) handleResetAdminPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"` // empty: generate a one-time password
	}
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
	if !p.adminWriteOK(w, "delete admin", p.Store.DeleteAdmin(r.Context(), t.Username)) {
		return
	}
	auditDetail(r, "role", t.Role)
	if !p.storeOK(w, "revoke sessions", p.Store.RevokeSessions(r.Context(), t.Username, "")) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
