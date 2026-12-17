package panel

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// principal is who a request acts for: a signed-in admin, or an API token
// acting for the admin who made it.
type principal struct {
	Admin string
	Role  authz.Role
	Perms authz.Set
	// TokenID and TokenName are set when the request carried an API token.
	TokenID, TokenName string
	// session is the cookie token of a console request.
	session string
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
	return principal{Admin: ss.Admin, Role: ss.Role, Perms: ss.Role.Permissions(), session: token}, nil
}

// authenticateToken checks an API token. Its permissions are its scopes
// within what its creator's role grants today, so demoting the creator also
// narrows the token, and never include what tokens cannot hold.
func (p *Panel) authenticateToken(r *http.Request, token string) (principal, error) {
	now := p.now()
	t, admin, err := p.Store.AuthAPIToken(r.Context(), token, now)
	if errors.Is(err, store.ErrBadCredentials) {
		return principal{}, errNoCredentials
	}
	if err != nil {
		return principal{}, err
	}
	if err := p.Store.TouchAPIToken(r.Context(), t.ID, clientIP(r), now); err != nil {
		return principal{}, err
	}
	perms := authz.Set{}
	for p := range authz.NewSet(t.Scopes...).Intersect(admin.Role.Permissions()) {
		if p.TokenGrantable() {
			perms[p] = true
		}
	}
	return principal{Admin: admin.Username, Role: admin.Role, Perms: perms, TokenID: t.ID, TokenName: t.Name}, nil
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

// can reports whether the request's principal holds perm; otherwise it has
// answered 403. Handlers use it for checks finer than the route, such as a
// user edit that goes past the billing fields.
func can(w http.ResponseWriter, r *http.Request, perm authz.Permission) bool {
	if principalFrom(r.Context()).Perms.Has(perm) {
		return true
	}
	forbid(w)
	return false
}
