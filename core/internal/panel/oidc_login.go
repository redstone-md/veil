package panel

import (
	"errors"
	"net/http"
	"slices"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// finishOIDCLink links the provider account to the admin who started the
// link, and sends them back to their account page.
func (p *Panel) finishOIDCLink(w http.ResponseWriter, r *http.Request, admin, issuer string, c oidcClaims) {
	auditActor(r, admin)
	err := p.Store.LinkIdentity(r.Context(), store.Identity{Admin: admin, Issuer: issuer, Subject: c.Subject, Email: c.Email}, p.now())
	switch {
	case errors.Is(err, store.ErrIdentityLinked):
		p.oidcFailed(w, r, true, errOIDCLinkedElsewhere)
	case err != nil:
		p.oidcUnavailable(w, r, true, "link identity", err)
	default:
		auditEvent(r, actionOIDCLinked)
		p.movePage(w, "/account")
	}
}

// finishOIDCLogin signs in the admin linked to the provider account, or,
// when the owner turned it on, creates one. With role mapping set up, the
// groups claim decides the admin's role at every sign-in, and an account
// in no mapped group is refused.
func (p *Panel) finishOIDCLogin(w http.ResponseWriter, r *http.Request, cfg oidcConfig, issuer string, c oidcClaims) {
	ctx := r.Context()
	role, grants, mapped := mappedAccess(cfg, c.Groups)
	if !mapped {
		p.oidcFailed(w, r, false, errOIDCNoRole)
		return
	}
	admin, err := p.Store.AdminByIdentity(ctx, issuer, c.Subject, p.now())
	switch {
	case errors.Is(err, store.ErrNotFound) && cfg.AutoCreate:
		var ok bool
		if admin, ok = p.createOIDCAdmin(w, r, issuer, c, role, grants); !ok {
			return
		}
	case errors.Is(err, store.ErrNotFound):
		p.oidcFailed(w, r, false, errOIDCNotLinked)
		return
	case err != nil:
		p.oidcUnavailable(w, r, false, "find identity", err)
		return
	default:
		if admin, err = p.syncOIDCRole(r, admin, cfg, role, grants); err != nil {
			p.oidcUnavailable(w, r, false, "apply mapped role", err)
			return
		}
	}
	if admin.Disabled {
		auditActor(r, admin.Username)
		p.oidcFailed(w, r, false, errOIDCDisabled)
		return
	}
	auditEvent(r, actionOIDCLogin)
	if p.completeSignIn(w, r, admin, methodOIDC, store.StageFull) {
		p.movePage(w, "/")
	}
}

// createOIDCAdmin makes an admin for a provider account on its first
// sign-in: named by the username claim, with the mapped role or viewer,
// and a random password nobody is shown. A name taken by another admin
// is refused rather than linked, so a provider account can never take
// over an existing admin. Otherwise it has answered and reports false.
func (p *Panel) createOIDCAdmin(w http.ResponseWriter, r *http.Request, issuer string, c oidcClaims,
	role authz.Role, grants []store.WorkspaceGrant) (store.Admin, bool) {
	ctx := r.Context()
	if !usernamePattern.MatchString(c.Username) {
		p.oidcFailed(w, r, false, errOIDCBadUsername)
		return store.Admin{}, false
	}
	if role == "" && len(grants) == 0 {
		role = authz.RoleViewer
	}
	pw, err := randomToken(oneTimePasswordSize)
	if err != nil {
		p.oidcUnavailable(w, r, false, "generate password", err)
		return store.Admin{}, false
	}
	err = p.Store.CreateAdmin(ctx, c.Username, pw, role, grants...)
	switch {
	case errors.Is(err, store.ErrDuplicateName):
		p.oidcFailed(w, r, false, errOIDCUsernameTaken)
		return store.Admin{}, false
	case errors.Is(err, store.ErrUnknownWorkspace):
		// The role map names a workspace that no longer exists.
		p.oidcFailed(w, r, false, errOIDCNoRole)
		return store.Admin{}, false
	case err != nil:
		p.oidcUnavailable(w, r, false, "create admin from OIDC", err)
		return store.Admin{}, false
	}
	if err := p.Store.LinkIdentity(ctx, store.Identity{Admin: c.Username, Issuer: issuer, Subject: c.Subject, Email: c.Email}, p.now()); err != nil {
		p.oidcUnavailable(w, r, false, "link identity", err)
		return store.Admin{}, false
	}
	auditDetail(r, "created", true)
	admin, err := p.Store.GetAdmin(ctx, c.Username)
	if err != nil {
		p.oidcUnavailable(w, r, false, "get admin", err)
		return store.Admin{}, false
	}
	return admin, true
}

// syncOIDCRole gives a linked admin the mapped role when role mapping is
// set up and it differs, ending their other sessions, which hold the old
// role. A change that would leave no owner, or no owner who can sign in
// without a password while password sign-in is off, keeps the current
// role.
func (p *Panel) syncOIDCRole(r *http.Request, a store.Admin, cfg oidcConfig, role authz.Role, grants []store.WorkspaceGrant) (store.Admin, error) {
	if cfg.GroupsClaim == "" || len(cfg.RoleMap) == 0 || (a.Role == role && slices.Equal(a.Grants, grants)) {
		return a, nil
	}
	guard, err := p.passwordlessGuard(r.Context())
	if err != nil {
		return a, err
	}
	updated, err := p.Store.UpdateAdmin(r.Context(), a.Username, guard, func(x *store.Admin) { x.Role, x.Grants = role, grants })
	if errors.Is(err, store.ErrLastOwner) || errors.Is(err, store.ErrNoOwnerSignIn) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	auditDetail(r, "role_from", a.Role)
	auditDetail(r, "role", updated.Role)
	return updated, p.Store.RevokeSessions(r.Context(), a.Username, "")
}

// limitStart bounds how often one address may begin a sign-in step that
// stores a challenge (an OIDC redirect, a passkey ceremony), so a client
// cannot fill the table; otherwise it has answered 429.
func (p *Panel) limitStart(w http.ResponseWriter, r *http.Request) bool {
	keys := addrKeys(clientIP(r))
	for i := range keys {
		keys[i] = addrKey{"start:" + keys[i].key, maxStartsPerMinute}
	}
	if p.logins.take(keys, p.now()) {
		return true
	}
	refuseLogin(w)
	return false
}

// maxStartsPerMinute is how many sign-in steps one address may begin a
// minute.
const maxStartsPerMinute = 30
