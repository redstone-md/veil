package panel

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// principal is who a request acts for: a signed-in admin, or an API token
// acting for the admin who made it.
type principal struct {
	Admin string
	Role  authz.Role // "" for a workspace admin
	// Perms admits a route: the role's permissions, or for a workspace
	// admin those of any of their workspaces. What a workspace admin may
	// do to one object is permsIn its workspace (see access_scope.go).
	Perms authz.Set
	// Grants maps each workspace of a workspace admin to their
	// permissions there; nil for a panel-wide admin.
	Grants map[string]authz.Set
	// TokenID and TokenName are set when the request carried an API token.
	TokenID, TokenName string
	// session is the cookie token of a console request; stage and
	// signedInAt are its sign-in's (see store.AdminSession).
	session    string
	stage      store.SessionStage
	signedInAt time.Time
}

// viaToken reports whether the request authenticated with an API token.
func (pr principal) viaToken() bool { return pr.TokenID != "" }

type principalKey struct{}

// principalFrom returns the principal apiHandler attached to ctx.
func principalFrom(ctx context.Context) principal {
	pr, _ := ctx.Value(principalKey{}).(principal)
	return pr
}

// errNoCredentials means the request carried no usable credentials.
var errNoCredentials = errors.New("panel: no credentials")

// authenticate finds the request's principal: an API token when the request
// has an Authorization header, else the session cookie. Missing or invalid
// credentials are errNoCredentials; anything else is a store failure.
func (p *Panel) authenticate(r *http.Request) (principal, error) {
	if h := r.Header.Get("Authorization"); h != "" {
		token, ok := strings.CutPrefix(h, "Bearer ")
		if !ok {
			return principal{}, errNoCredentials
		}
		return p.authenticateToken(r, token)
	}
	ss, token, ok := p.sessionOf(r)
	if !ok {
		return principal{}, errNoCredentials
	}
	var grants []store.WorkspaceGrant
	if ss.Role == "" {
		var err error
		if grants, err = p.Store.AdminGrants(r.Context(), ss.Admin); err != nil {
			return principal{}, err
		}
	}
	pr := newPrincipal(ss.Admin, ss.Role, grants, nil)
	pr.session, pr.stage, pr.signedInAt = token, ss.Stage, ss.CreatedAt
	return pr, nil
}

// authenticateToken checks an API token. Its permissions are its role's or
// its scopes (tokenPermissions) within what its creator's role or
// workspace roles grant today, so demoting the creator also narrows the
// token, and never include what tokens cannot hold. A token of a
// workspace admin has their workspaces.
func (p *Panel) authenticateToken(r *http.Request, token string) (principal, error) {
	now := p.now()
	t, admin, err := p.Store.AuthAPIToken(r.Context(), token, now)
	if errors.Is(err, store.ErrBadCredentials) {
		return principal{}, errNoCredentials
	}
	if err != nil {
		return principal{}, err
	}
	// The last use is bookkeeping: failing to record it does not refuse a
	// valid token.
	if err := p.Store.TouchAPIToken(r.Context(), t.ID, clientIP(r), now); err != nil {
		p.logger().Warn("record api token use", "token", t.ID, "err", err)
	}
	held := tokenPermissions(t)
	keep := func(p authz.Permission) bool { return held.Has(p) && p.TokenGrantable() }
	pr := newPrincipal(admin.Username, admin.Role, admin.Grants, keep)
	pr.TokenID, pr.TokenName = t.ID, t.Name
	return pr, nil
}

// allowed reports whether pr may call the route pattern. A route with no
// rule is refused, so a new route stays closed until it is given one.
func allowed(pr principal, pattern string) bool {
	rule, ok := routeRules[pattern]
	switch {
	case !ok:
		return false
	case rule.consoleOnly && pr.viaToken():
		return false
	case rule.panelOnly && pr.scoped():
		return false
	case pr.stage == store.StageEnroll && !rule.enroll:
		// The panel requires a second factor this admin has yet to set up.
		return false
	case rule.perm == "":
		return true
	}
	return pr.Perms.Has(rule.perm)
}

// forbid answers 403 with the code the console turns into a message.
func forbid(w http.ResponseWriter) {
	writeError(w, http.StatusForbidden, errForbidden)
}

// errForbidden is the error code of a request its principal may not make.
const errForbidden = "forbidden"

// can reports whether the request's principal holds perm, in the workspace
// of the object the route names when it names one; otherwise it has
// answered 403. Handlers use it for checks finer than the route, such as a
// user edit that goes past the billing fields.
func can(w http.ResponseWriter, r *http.Request, perm authz.Permission) bool {
	pr, perms := principalFrom(r.Context()), principalFrom(r.Context()).Perms
	if ws, ok := objectWorkspace(r.Context()); ok {
		perms = pr.permsIn(ws)
	}
	if perms.Has(perm) {
		return true
	}
	forbid(w)
	return false
}
