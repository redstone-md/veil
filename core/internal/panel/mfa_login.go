package panel

import (
	"errors"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// The step between a right password and the second factor: a challenge
// in the store whose token rides in an HttpOnly cookie scoped to the
// sign-in routes, so page scripts never see it.
const (
	mfaCookie     = "veil_mfa"
	mfaKind       = "mfa"
	mfaTTL        = 5 * time.Minute
	mfaMaxTries   = 5
	authPath      = "/api/auth/"
	actionMFAFail = "auth.2fa_failed"
)

// secondStepView tells the console which second factors the admin may use.
// Its next is "2fa"; a sign-in that must set one up first answers only
// {"next": "enroll"}, which the API documentation describes with this type.
type secondStepView struct {
	Next    string `json:"next" enum:"2fa,enroll"`
	TOTP    bool   `json:"totp"`
	Passkey bool   `json:"passkey"`
}

// codeRequest is the body of the routes that take a TOTP or recovery code.
type codeRequest struct {
	Code string `json:"code"`
}

// startSecondStep answers a right password of an admin with factors: the
// step's cookie and the factors to ask for. No session opens yet, and the
// audit log records nothing until the second factor passes or fails.
func (p *Panel) startSecondStep(w http.ResponseWriter, r *http.Request, admin store.Admin, f store.Factors) {
	now := p.now()
	token, err := p.Store.NewChallenge(r.Context(), store.Challenge{Kind: mfaKind, Admin: admin.Username}, now, now.Add(mfaTTL))
	if err != nil {
		p.fail(w, "start second step", err)
		return
	}
	skipAudit(r)
	mfaTokenCookie.set(w, r, token)
	writeJSON(w, http.StatusOK, secondStepView{Next: "2fa", TOTP: f.TOTP, Passkey: f.Passkeys > 0})
}

// handleSecondFactor is POST /api/auth/2fa: a TOTP or recovery code for
// the step the cookie names. Codes are guesses like passwords: they take
// the sign-in pace and the address budget, and also a budget per admin
// and mfaMaxTries per step, so a stolen password buys few code guesses.
func (p *Panel) handleSecondFactor(w http.ResponseWriter, r *http.Request) {
	var req codeRequest
	if !readJSON(w, r, &req) {
		return
	}
	token := cookieValue(r, mfaCookie)
	if token == "" {
		writeError(w, http.StatusUnauthorized, errStepExpired)
		return
	}
	ctx := r.Context()
	step, err := p.Store.PeekChallenge(ctx, token, mfaKind, p.now())
	if !p.challengeOK(w, err) {
		return
	}
	a, ok := p.beginAttempt(w, r, adminKey(step.Admin))
	if !ok {
		return
	}
	if _, err := p.Store.TryChallenge(ctx, token, mfaKind, mfaMaxTries, p.now()); err != nil {
		a.notAGuess()
		if errors.Is(err, store.ErrNotFound) {
			mfaTokenCookie.set(w, r, "")
		}
		p.challengeOK(w, err)
		return
	}
	method, err := p.checkCode(ctx, step.Admin, req.Code)
	if err != nil {
		a.notAGuess()
		p.fail(w, "check code", err)
		return
	}
	auditTarget(r, "admin", step.Admin, "")
	if method == "" {
		auditActor(r, step.Admin)
		auditEvent(r, actionMFAFail)
		a.failed(w, errWrongCode)
		return
	}
	p.finishSecondStep(w, r, a, token, step.Admin, method)
}

// finishSecondStep ends the step token names with a session for admin,
// after its second factor passed by method.
func (p *Panel) finishSecondStep(w http.ResponseWriter, r *http.Request, a *attempt, token, username, method string) {
	ctx := r.Context()
	step, err := p.Store.TakeChallenge(ctx, token, mfaKind, p.now())
	if err == nil && step.Admin != username {
		err = store.ErrNotFound
	}
	if !p.challengeOK(w, err) {
		a.notAGuess()
		return
	}
	mfaTokenCookie.set(w, r, "")
	admin, err := p.Store.GetAdmin(ctx, username)
	if errors.Is(err, store.ErrNotFound) {
		admin.Username, admin.Disabled = username, true // removed meanwhile: refused below
	} else if err != nil {
		a.notAGuess()
		p.fail(w, "get admin", err)
		return
	}
	a.succeeded()
	if p.completeSignIn(w, r, admin, method, store.StageFull) {
		w.WriteHeader(http.StatusNoContent)
	}
}
