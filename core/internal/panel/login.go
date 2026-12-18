package panel

import (
	"context"
	"errors"
	"mime"
	"net/http"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// isJSON reports whether the request declares an application/json body.
func isJSON(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json"
}

// verifyPassword checks an admin's password within the bound on concurrent
// bcrypt comparisons. A client that gives up first gets ctx's error.
func (p *Panel) verifyPassword(ctx context.Context, username, password string) (store.Admin, error) {
	if !p.verifies.acquire(ctx) {
		return store.Admin{}, ctx.Err()
	}
	defer p.verifies.release()
	return p.Store.VerifyAdmin(ctx, username, password)
}

// loginRequest is the body of POST /api/login.
type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// handleLogin checks a password. With no second factor it opens a
// session (204), or, when the panel requires a second factor, a session
// that may only set one up (200 {"next":"enroll"}). With one it answers
// 200 {"next":"2fa", ...} and a short-lived cookie for POST /api/auth/2fa
// or a passkey (see mfa_login.go).
func (p *Panel) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	a, ok := p.beginAttempt(w, r)
	if !ok {
		return
	}
	settings, err := p.Store.GetAuthSettings(ctx)
	if err != nil {
		a.notAGuess()
		p.fail(w, "read sign-in settings", err)
		return
	}
	if settings.PasswordLoginOff {
		a.notAGuess()
		writeError(w, http.StatusForbidden, errPasswordLoginOff)
		return
	}
	admin, err := p.verifyPassword(ctx, req.Username, req.Password)
	switch {
	case errors.Is(err, store.ErrBadCredentials):
		auditTarget(r, "admin", req.Username, "")
		auditEvent(r, actionLoginFailed)
		a.failed(w, "")
		return
	case ctx.Err() != nil:
		a.notAGuess()
		return
	case err != nil:
		a.notAGuess()
		p.fail(w, "verify admin", err)
		return
	}
	factors, err := p.Store.SecondFactorsOf(ctx, admin.Username)
	if err != nil {
		a.notAGuess()
		p.fail(w, "read second factors", err)
		return
	}
	if factors.Any() {
		// The address's budget is cleared only once the second factor
		// passes, so a known password buys no extra code guesses.
		a.notAGuess()
		p.startSecondStep(w, r, admin, factors)
		return
	}
	stage := store.StageFull
	if settings.Require2FA {
		stage = store.StageEnroll
	}
	a.succeeded()
	if !p.completeSignIn(w, r, admin, methodPassword, stage) {
		return
	}
	if stage == store.StageEnroll {
		writeJSON(w, http.StatusOK, map[string]string{"next": "enroll"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (p *Panel) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := p.Store.CloseSession(r.Context(), c.Value); err != nil {
			p.fail(w, "close session", err)
			return
		}
	}
	auditTarget(r, "admin", principalFrom(r.Context()).Admin, "")
	sessionTokenCookie.set(w, r, "")
	w.WriteHeader(http.StatusNoContent)
}
