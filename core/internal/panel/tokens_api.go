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
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	Prefix     string             `json:"prefix"` // the token's public start, to recognise it by
	Scopes     []authz.Permission `json:"scopes"`
	CreatedBy  string             `json:"created_by"`
	CreatedAt  int64              `json:"created_at"`
	ExpiresAt  *int64             `json:"expires_at,omitempty"`
	LastUsedAt *int64             `json:"last_used_at,omitempty"`
	LastUsedIP string             `json:"last_used_ip,omitempty"`
}

func toTokenView(t store.APIToken) tokenView {
	return tokenView{
		ID: t.ID, Name: t.Name, Prefix: store.APITokenPrefix + t.ID, Scopes: t.Scopes, CreatedBy: t.CreatedBy,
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

// tokenScopes turns a request's scopes or role into the permissions a
// token gets, or returns an error code. A role stands for its permissions
// that tokens may hold: for a workspace admin, those it grants in a
// workspace.
func tokenScopes(scopes []authz.Permission, role authz.Role, inWorkspace bool) (authz.Set, string) {
	if role != "" {
		perms := role.Permissions()
		if inWorkspace {
			perms = role.WorkspacePermissions()
		}
		if !role.Valid() || len(scopes) > 0 || len(perms) == 0 {
			return nil, errBadScopes
		}
		for perm := range perms {
			if perm.TokenGrantable() {
				scopes = append(scopes, perm)
			}
		}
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

// handleCreateToken issues an API token for the caller. Its scopes must lie
// within the caller's own role; the token is answered once.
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
	scopes, code := tokenScopes(req.Scopes, req.Role, pr.scoped())
	if code != "" {
		writeError(w, http.StatusBadRequest, code)
		return
	}
	if !pr.Perms.Covers(scopes) {
		writeError(w, http.StatusForbidden, errScopeAbove)
		return
	}
	t := store.APIToken{Name: req.Name, Scopes: scopes.List(), CreatedBy: pr.Admin}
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
	auditDetail(r, "scopes", t.Scopes)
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
