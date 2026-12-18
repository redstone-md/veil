package panel

import (
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Error codes of the token endpoints.
const (
	errBadTokenName   = "bad_token_name"
	errBadScopes      = "bad_scopes"
	errScopeAbove     = "scope_exceeds_role"
	errBadTokenExpiry = "bad_token_expiry"
)

const maxTokenName = 64

type tokenView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Prefix string `json:"prefix"` // the token's public start, to recognise it by
	// Role is set for a token that stands for a role; Scopes are then that
	// role's permissions a token may hold, as they are now.
	Role       authz.Role         `json:"role,omitempty"`
	Scopes     []authz.Permission `json:"scopes"`
	CreatedBy  string             `json:"created_by"`
	CreatedAt  int64              `json:"created_at"`
	ExpiresAt  *int64             `json:"expires_at,omitempty"`
	LastUsedAt *int64             `json:"last_used_at,omitempty"`
	LastUsedIP string             `json:"last_used_ip,omitempty"`
}

func toTokenView(t store.APIToken) tokenView {
	return tokenView{
		ID: t.ID, Name: t.Name, Prefix: store.APITokenPrefix + t.ID, Role: t.Role, Scopes: tokenPermissions(t).List(),
		CreatedBy: t.CreatedBy,
		CreatedAt: t.CreatedAt.Unix(), ExpiresAt: unixPtr(t.ExpiresAt), LastUsedAt: unixPtr(t.LastUsedAt),
		LastUsedIP: t.LastUsedIP,
	}
}

// handleListTokens answers every token, or for a workspace admin the
// tokens of the admins they can see, their own included.
func (p *Panel) handleListTokens(w http.ResponseWriter, r *http.Request) {
	list, err := p.tokensVisible(r)
	if err != nil {
		p.fail(w, "list api tokens", err)
		return
	}
	out := make([]tokenView, 0, len(list))
	for _, t := range list {
		out = append(out, toTokenView(t))
	}
	writeJSON(w, http.StatusOK, out)
}

// tokensVisible lists the tokens the caller may see and revoke.
func (p *Panel) tokensVisible(r *http.Request) ([]store.APIToken, error) {
	list, err := p.Store.ListAPITokens(r.Context())
	pr := principalFrom(r.Context())
	if err != nil || !pr.scoped() {
		return list, err
	}
	admins, err := p.visibleAdmins(r.Context(), pr)
	if err != nil {
		return nil, err
	}
	out := list[:0]
	for _, t := range list {
		if admins[t.CreatedBy] {
			out = append(out, t)
		}
	}
	return out, nil
}

// tokenPermissions is what a token may do before its creator's roles
// narrow it: the permissions its role grants that tokens may hold, or its
// scopes.
func tokenPermissions(t store.APIToken) authz.Set {
	if t.Role == "" {
		return authz.NewSet(t.Scopes...)
	}
	out := authz.Set{}
	for perm := range t.Role.Permissions() {
		if perm.TokenGrantable() {
			out[perm] = true
		}
	}
	return out
}

// newTokenGrant checks what a new token is asked to stand for, a role or
// a list of scopes, and returns the permissions it would hold now, or an
// error code. For a workspace admin a role stands for what it grants in a
// workspace.
func newTokenGrant(scopes []authz.Permission, role authz.Role, inWorkspace bool) (authz.Set, string) {
	if role != "" {
		if !role.Valid() || len(scopes) > 0 {
			return nil, errBadScopes
		}
		perms := tokenPermissions(store.APIToken{Role: role})
		if inWorkspace {
			perms = perms.Intersect(role.WorkspacePermissions())
		}
		if len(perms) == 0 {
			return nil, errBadScopes
		}
		return perms, ""
	}
	if len(scopes) == 0 {
		return nil, errBadScopes
	}
	for _, perm := range scopes {
		if !perm.Valid() || !perm.TokenGrantable() {
			return nil, errBadScopes
		}
	}
	return authz.NewSet(scopes...), ""
}

// handleCreateToken issues an API token for the caller, for a role or a
// list of scopes. What it holds must lie within the caller's own role; the
// token is answered once.
func (p *Panel) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string             `json:"name"`
		Scopes    []authz.Permission `json:"scopes"`
		Role      authz.Role         `json:"role"`
		ExpiresAt *int64             `json:"expires_at"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Name == "" || utf8.RuneCountInString(req.Name) > maxTokenName {
		writeError(w, http.StatusBadRequest, errBadTokenName)
		return
	}
	pr := principalFrom(r.Context())
	perms, code := newTokenGrant(req.Scopes, req.Role, pr.scoped())
	if code != "" {
		writeError(w, http.StatusBadRequest, code)
		return
	}
	if !pr.Perms.Covers(perms) {
		writeError(w, http.StatusForbidden, errScopeAbove)
		return
	}
	t := store.APIToken{Name: req.Name, Role: req.Role, CreatedBy: pr.Admin}
	if req.Role == "" {
		t.Scopes = perms.List()
	}
	if req.ExpiresAt != nil {
		exp := time.Unix(*req.ExpiresAt, 0)
		if !exp.After(p.now()) {
			writeError(w, http.StatusBadRequest, errBadTokenExpiry)
			return
		}
		t.ExpiresAt = &exp
	}
	t, secret, err := p.Store.CreateAPIToken(r.Context(), t, p.now())
	if err != nil {
		p.fail(w, "create api token", err)
		return
	}
	auditTarget(r, "token", t.ID, t.Name)
	if t.Role != "" {
		auditDetail(r, "role", t.Role)
	} else {
		auditDetail(r, "scopes", t.Scopes)
	}
	auditDetail(r, "expires_at", unixPtr(t.ExpiresAt))
	writeJSON(w, http.StatusCreated, map[string]any{"token": toTokenView(t), "secret": secret})
}

func (p *Panel) handleDeleteToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	list, err := p.tokensVisible(r)
	if err != nil {
		p.fail(w, "list api tokens", err)
		return
	}
	found := false
	for _, t := range list {
		if t.ID == id {
			found = true
			auditTarget(r, "token", t.ID, t.Name)
			auditDetail(r, "created_by", t.CreatedBy)
		}
	}
	if !found {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if p.storeOK(w, "delete api token", p.Store.DeleteAPIToken(r.Context(), id)) {
		w.WriteHeader(http.StatusNoContent)
	}
}
