package panel

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Sign-in methods, as audit details name them.
const (
	methodPassword = "password"
	methodTOTP     = "password+totp"
	methodRecovery = "password+recovery_code"
	methodPasskey2 = "password+passkey"
	methodPasskey  = "passkey"
	methodOIDC     = "oidc"
)

// Error codes of the sign-in steps; the console maps them to messages.
const (
	errPasswordLoginOff = "password_login_disabled"
	errReauth           = "reauth_required"
	errWrongCode        = "wrong_code"
	errStepExpired      = "sign_in_expired"
)

// recentSignIn is how old a session may be for changes to its own sign-in
// methods: a session token stolen later cannot add a way in.
const recentSignIn = 15 * time.Minute

// attempt is one guess at a sign-in secret, a password or a code, taken
// under the sign-in limits: the global failure pace and the buckets of the
// client's address (see auth.go), plus any extra buckets.
type attempt struct {
	p    *Panel
	keys []addrKey
}

// beginAttempt takes the attempt's pace token and address budget and
// waits its turn; otherwise it has answered (429), or the client left.
// The pace goes first, so an attempt it refuses spends nothing of its
// address's budget; one its address refuses returns the pace token.
func (p *Panel) beginAttempt(w http.ResponseWriter, r *http.Request, extra ...addrKey) (*attempt, bool) {
	keys, now := append(addrKeys(clientIP(r)), extra...), p.now()
	turn, ok := p.pace.reserve(now)
	if !ok {
		refuseLogin(w)
		return nil, false
	}
	if !p.logins.take(keys, now) {
		p.pace.refund()
		refuseLogin(w)
		return nil, false
	}
	if !sleepCtx(r.Context(), turn) {
		p.pace.refund()
		return nil, false
	}
	return &attempt{p, keys}, true
}

// notAGuess returns the pace token of an attempt that did not fail: a
// right password waiting for its second factor, or a server error.
func (a *attempt) notAGuess() { a.p.pace.refund() }

// succeeded ends a sign-in: its pace token comes back and its buckets
// are forgotten.
func (a *attempt) succeeded() {
	a.p.pace.refund()
	a.p.logins.clear(a.keys)
}

// failed answers a wrong secret after the failed-sign-in delay.
func (a *attempt) failed(w http.ResponseWriter, code string) {
	a.p.stats.loginFailures.Add(1)
	time.Sleep(failedLoginDelay)
	if code == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	writeError(w, http.StatusUnauthorized, code)
}

// refused answers a wrong password or code given to change the caller's
// own sign-in (400 with code) after the failed-sign-in delay. The attempt
// keeps its pace token and buckets, as a failed sign-in does.
func (a *attempt) refused(w http.ResponseWriter, code string) {
	time.Sleep(failedLoginDelay)
	writeError(w, http.StatusBadRequest, code)
}

// ownAttempt begins a guess at the caller's own password or code, under
// the sign-in limits and the caller's per-admin bucket, so a stolen
// session cannot guess them faster than a sign-in could; otherwise it has
// answered.
func (p *Panel) ownAttempt(w http.ResponseWriter, r *http.Request) (*attempt, bool) {
	return p.beginAttempt(w, r, adminKey(principalFrom(r.Context()).Admin))
}

// adminKey is the bucket of second-factor guesses at one admin, from any
// address: someone who has the password gets as few code guesses as one
// address gets password guesses.
func adminKey(admin string) addrKey { return addrKey{"admin:" + admin, loginAttemptsPerIP} }

// completeSignIn opens a session for admin once every step of a sign-in
// has passed, at stage, and records method in the audit entry. A disabled
// admin is refused (401). Otherwise it has answered on failure and
// reports false.
func (p *Panel) completeSignIn(w http.ResponseWriter, r *http.Request, admin store.Admin, method string, stage store.SessionStage) bool {
	ctx := r.Context()
	auditActor(r, admin.Username)
	auditTarget(r, "admin", admin.Username, "")
	auditDetail(r, "method", method)
	if admin.Disabled {
		w.WriteHeader(http.StatusUnauthorized)
		return false
	}
	if err := p.auditLoginWorkspace(r, admin); err != nil {
		p.fail(w, "read admin workspaces", err)
		return false
	}
	if err := p.Store.RecordAdminLogin(ctx, admin.Username, p.now()); err != nil {
		p.fail(w, "record admin login", err)
		return false
	}
	token, err := p.openSession(ctx, admin.Username, admin.Role, stage)
	if err != nil {
		p.fail(w, "open session", err)
		return false
	}
	if stage == store.StageEnroll {
		auditDetail(r, "enrollment_required", true)
	}
	sessionTokenCookie.set(w, r, token)
	return true
}

// recent reports whether the caller signed in within recentSignIn;
// otherwise it has answered 403 reauth_required.
func (p *Panel) recent(w http.ResponseWriter, r *http.Request) bool {
	if p.now().Sub(principalFrom(r.Context()).session.signedInAt) <= recentSignIn {
		return true
	}
	writeError(w, http.StatusForbidden, errReauth)
	return false
}

// upgradeSession turns the caller's enrollment session into a full one
// once they have a second factor: the old token ends and a new one is
// set. A full session is left as it is.
func (p *Panel) upgradeSession(w http.ResponseWriter, r *http.Request) bool {
	pr := principalFrom(r.Context())
	if pr.session.stage != store.StageEnroll {
		return true
	}
	if !p.storeOK(w, "close session", p.Store.CloseSession(r.Context(), pr.session.token)) {
		return false
	}
	token, err := p.openSession(r.Context(), pr.Admin, pr.Role, store.StageFull)
	if err != nil {
		p.fail(w, "open session", err)
		return false
	}
	sessionTokenCookie.set(w, r, token)
	return true
}

// tokenCookie is an HttpOnly cookie that carries a session or a sign-in
// step's token. sameSite is Strict but for the OIDC step, which comes back
// from the provider's site.
type tokenCookie struct {
	name, path string
	ttl        time.Duration
	sameSite   http.SameSite
}

// The cookies of a session and of the sign-in steps.
var (
	sessionTokenCookie = tokenCookie{sessionCookie, "/", sessionTTL, http.SameSiteStrictMode}
	mfaTokenCookie     = tokenCookie{mfaCookie, authPath, mfaTTL, http.SameSiteStrictMode}
	oidcTokenCookie    = tokenCookie{oidcCookie, oidcPath, oidcTTL, http.SameSiteLaxMode}
)

// set hands the browser value, or clears the cookie when value is empty.
func (c tokenCookie) set(w http.ResponseWriter, r *http.Request, value string) {
	maxAge := int(c.ttl / time.Second)
	if value == "" {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name: c.name, Value: value, Path: c.path, MaxAge: maxAge,
		HttpOnly: true, Secure: r.TLS != nil, SameSite: c.sameSite,
	})
}

// randomToken returns size random bytes as URL-safe base64 without
// padding: the panel's one-time passwords and OIDC state and nonce.
func randomToken(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// cookieValue returns the request's cookie name, or "".
func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

// challengeOK reports whether err is nil; otherwise it has answered: 401
// sign_in_expired for a step that is gone, 500 for anything else.
func (p *Panel) challengeOK(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusUnauthorized, errStepExpired)
	default:
		p.fail(w, "read sign-in step", err)
	}
	return false
}
