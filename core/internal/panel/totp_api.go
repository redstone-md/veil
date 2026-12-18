package panel

import (
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Error codes of the two-step verification endpoints.
const (
	errTOTPEnabled    = "totp_enabled"
	errNoTOTPPending  = "totp_not_started"
	errFactorRequired = "second_factor_required"
)

// totpSetupView is a new TOTP secret, shown once: the secret for manual
// entry, its otpauth:// URI and that URI as a QR code PNG.
type totpSetupView struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
	QRPNG  string `json:"qr_png"` // base64
}

// handleStartTOTP is POST /api/me/2fa/totp: a new pending secret, which
// a code confirms. A pending secret from an earlier start is replaced.
func (p *Panel) handleStartTOTP(w http.ResponseWriter, r *http.Request) {
	if !p.recent(w, r) {
		return
	}
	pr := principalFrom(r.Context())
	auditTarget(r, "admin", pr.Admin, "")
	account := pr.Admin
	if _, host, err := p.consoleOrigin(); err == nil {
		account += "@" + host
	}
	key, err := newTOTPKey(account)
	if err != nil {
		p.fail(w, "generate totp secret", err)
		return
	}
	sealed, err := Seal(p.Secret, []byte(key.Secret()))
	if err != nil {
		p.fail(w, "seal totp secret", err)
		return
	}
	err = p.Store.StartTOTP(r.Context(), pr.Admin, sealed, p.now())
	if errors.Is(err, store.ErrTOTPEnabled) {
		writeError(w, http.StatusConflict, errTOTPEnabled)
		return
	}
	if !p.storeOK(w, "start totp", err) {
		return
	}
	png, err := qrPNG(key.URL())
	if err != nil {
		p.fail(w, "render totp qr", err)
		return
	}
	writeJSON(w, http.StatusOK, totpSetupView{key.Secret(), key.URL(), base64.StdEncoding.EncodeToString(png)})
}

// handleConfirmTOTP is POST /api/me/2fa/totp/confirm: the first code from
// the app turns TOTP on and answers the recovery codes, shown once. An
// enrollment session becomes a full one. The code is a guess under the
// sign-in limits, as the other codes are.
func (p *Panel) handleConfirmTOTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ctx, pr := r.Context(), principalFrom(r.Context())
	auditTarget(r, "admin", pr.Admin, "")
	a, ok := p.ownAttempt(w, r)
	if !ok {
		return
	}
	t, err := p.Store.GetTOTP(ctx, pr.Admin)
	if errors.Is(err, store.ErrNotFound) || (err == nil && t.Enabled) {
		a.notAGuess()
		writeError(w, http.StatusConflict, errNoTOTPPending)
		return
	}
	if err != nil {
		a.notAGuess()
		p.fail(w, "read totp", err)
		return
	}
	secret, err := Unseal(p.Secret, t.SecretSealed)
	if err != nil {
		a.notAGuess()
		p.fail(w, "unseal totp secret", err)
		return
	}
	step, ok := matchTOTP(string(secret), normalizeCode(req.Code), p.now(), 0)
	if !ok {
		a.refused(w, errWrongCode)
		return
	}
	a.succeeded()
	codes, err := newRecoveryCodes()
	if err != nil {
		p.fail(w, "generate recovery codes", err)
		return
	}
	if !p.storeOK(w, "confirm totp", p.Store.ConfirmTOTP(ctx, pr.Admin, step, normalizeCodes(codes))) {
		return
	}
	if !p.upgradeSession(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"recovery_codes": codes})
}

// handleDisableTOTP is POST /api/me/2fa/totp/disable: with the password and
// a current code (or a recovery code) it turns TOTP off and drops the
// recovery codes. When the panel requires a second factor, the last one
// cannot go.
func (p *Panel) handleDisableTOTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ctx, pr := r.Context(), principalFrom(r.Context())
	auditTarget(r, "admin", pr.Admin, "")
	a, ok := p.ownAttempt(w, r)
	if !ok || !p.checkOwnPassword(w, r, a, req.Password) {
		return
	}
	method, err := p.checkCode(ctx, pr.Admin, req.Code)
	if err != nil {
		a.notAGuess()
		p.fail(w, "check code", err)
		return
	}
	if method == "" {
		a.refused(w, errWrongCode)
		return
	}
	a.succeeded()
	f, err := p.Store.SecondFactorsOf(ctx, pr.Admin)
	if err != nil {
		p.fail(w, "read second factors", err)
		return
	}
	if !p.factorMayGo(w, r, f.Passkeys > 0) {
		return
	}
	if !p.storeOK(w, "disable totp", p.Store.DisableTOTP(ctx, pr.Admin)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRenewRecoveryCodes is POST /api/me/2fa/recovery-codes: a current
// TOTP code from a recent sign-in replaces every recovery code with ten
// new ones, shown once.
func (p *Panel) handleRenewRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &req) || !p.recent(w, r) {
		return
	}
	ctx, pr := r.Context(), principalFrom(r.Context())
	auditTarget(r, "admin", pr.Admin, "")
	a, ok := p.ownAttempt(w, r)
	if !ok {
		return
	}
	valid, err := p.checkTOTP(ctx, pr.Admin, req.Code)
	switch {
	case errors.Is(err, errNoTOTP):
		a.notAGuess()
		writeError(w, http.StatusConflict, errNoTOTPPending)
		return
	case err != nil:
		a.notAGuess()
		p.fail(w, "check code", err)
		return
	case !valid:
		a.refused(w, errWrongCode)
		return
	}
	a.succeeded()
	codes, err := newRecoveryCodes()
	if err != nil {
		p.fail(w, "generate recovery codes", err)
		return
	}
	if !p.storeOK(w, "renew recovery codes", p.Store.ReplaceRecoveryCodes(ctx, pr.Admin, normalizeCodes(codes))) {
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"recovery_codes": codes})
}

// factorMayGo reports whether the caller may remove a second factor when
// othersLeft says whether another remains; otherwise it has answered 409:
// the panel requires one.
func (p *Panel) factorMayGo(w http.ResponseWriter, r *http.Request, othersLeft bool) bool {
	if othersLeft {
		return true
	}
	a, err := p.Store.GetAuthSettings(r.Context())
	if err != nil {
		p.fail(w, "read sign-in settings", err)
		return false
	}
	if a.Require2FA {
		writeError(w, http.StatusConflict, errFactorRequired)
		return false
	}
	return true
}

// checkOwnPassword checks the caller's password as attempt a; otherwise
// it has answered 400 wrong_password, at the pace of a failed sign-in.
func (p *Panel) checkOwnPassword(w http.ResponseWriter, r *http.Request, a *attempt, password string) bool {
	_, err := p.verifyPassword(r.Context(), principalFrom(r.Context()).Admin, password)
	switch {
	case errors.Is(err, store.ErrBadCredentials):
		a.refused(w, errWrongPassword)
		return false
	case r.Context().Err() != nil:
		a.notAGuess()
		return false
	case err != nil:
		a.notAGuess()
		p.fail(w, "verify admin", err)
		return false
	}
	return true
}
