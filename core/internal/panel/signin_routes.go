package panel

import (
	"errors"
	"net/http"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// signInRoutes are the endpoints of the sign-in methods (ADR-0010).
func (p *Panel) signInRoutes() []apiRoute {
	return []apiRoute{
		{"GET /api/auth/methods", p.handleSignInMethods},
		{"POST /api/auth/2fa", p.handleSecondFactor},
		{"POST /api/auth/passkey/begin", p.handleBeginPasskeyLogin},
		{"POST /api/auth/passkey", p.handleFinishPasskeyLogin},
		{"POST /api/auth/oidc/start", p.handleOIDCStart},
		{"GET /api/auth/oidc/callback", p.handleOIDCCallback},
		{"GET /api/auth/settings", p.handleGetSignInSettings},
		{"PUT /api/auth/settings", p.handlePutSignInSettings},
		{"GET /api/me/2fa", p.handleMySignIn},
		{"POST /api/me/2fa/totp", p.handleStartTOTP},
		{"POST /api/me/2fa/totp/confirm", p.handleConfirmTOTP},
		{"POST /api/me/2fa/totp/disable", p.handleDisableTOTP},
		{"POST /api/me/2fa/recovery-codes", p.handleRenewRecoveryCodes},
		{"POST /api/me/passkeys/begin", p.handleBeginPasskey},
		{"POST /api/me/passkeys", p.handleAddPasskey},
		{"DELETE /api/me/passkeys/{id}", p.handleDeletePasskey},
		{"POST /api/me/oidc/link", p.handleOIDCLink},
		{"DELETE /api/me/oidc/{id}", p.handleOIDCUnlink},
		{"POST /api/admins/{username}/2fa/reset", p.handleResetAdmin2FA},
	}
}

// mySignInView is the caller's sign-in methods for the account page.
type mySignInView struct {
	TOTP              bool           `json:"totp"`
	RecoveryCodesLeft int            `json:"recovery_codes_left"`
	Passkeys          []passkeyView  `json:"passkeys"`
	Identities        []identityView `json:"identities"`
	// Required: the panel requires a second factor. OIDCName is the
	// provider's button label when one is enabled.
	Required          bool   `json:"required"`
	PasskeysAvailable bool   `json:"passkeys_available"`
	OIDCName          string `json:"oidc_name,omitempty"`
}

type identityView struct {
	ID        string `json:"id"`
	Issuer    string `json:"issuer"`
	Email     string `json:"email"`
	CreatedAt int64  `json:"created_at"`
	LastLogin *int64 `json:"last_login,omitempty"`
}

// handleMySignIn is GET /api/me/2fa.
func (p *Panel) handleMySignIn(w http.ResponseWriter, r *http.Request) {
	ctx, admin := r.Context(), principalFrom(r.Context()).Admin
	a, c, err := p.signInSettings(ctx)
	if err != nil {
		p.fail(w, "read sign-in settings", err)
		return
	}
	v := mySignInView{Passkeys: []passkeyView{}, Identities: []identityView{}, Required: a.Require2FA}
	if c.Enabled {
		v.OIDCName = c.Name
	}
	_, rpErr := p.relyingParty()
	v.PasskeysAvailable = rpErr == nil
	t, err := p.Store.GetTOTP(ctx, admin)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		p.fail(w, "read totp", err)
		return
	}
	v.TOTP = err == nil && t.Enabled
	if v.RecoveryCodesLeft, err = p.Store.RecoveryCodesLeft(ctx, admin); err != nil {
		p.fail(w, "count recovery codes", err)
		return
	}
	keys, err := p.Store.Passkeys(ctx, admin)
	if err != nil {
		p.fail(w, "list passkeys", err)
		return
	}
	for _, k := range keys {
		v.Passkeys = append(v.Passkeys, toPasskeyView(k))
	}
	ids, err := p.Store.Identities(ctx, admin)
	if err != nil {
		p.fail(w, "list identities", err)
		return
	}
	for _, i := range ids {
		v.Identities = append(v.Identities, identityView{i.ID, i.Issuer, i.Email, i.CreatedAt.Unix(), unixPtr(i.LastLogin)})
	}
	writeJSON(w, http.StatusOK, v)
}

// handleResetAdmin2FA is POST /api/admins/{username}/2fa/reset, for an
// owner: it removes another admin's TOTP, recovery codes and passkeys and
// ends their sessions, for an admin who lost their device. While password
// sign-in is off, it cannot take the last passkey an owner signs in with.
func (p *Panel) handleResetAdmin2FA(w http.ResponseWriter, r *http.Request) {
	t, ok := p.target(w, r)
	if !ok {
		return
	}
	guard, err := p.passwordlessGuard(r.Context())
	if err != nil {
		p.fail(w, "read sign-in settings", err)
		return
	}
	err = p.Store.ResetSecondFactors(r.Context(), t.Username, guard)
	if errors.Is(err, store.ErrNoOwnerSignIn) {
		writeError(w, http.StatusConflict, errNoOwnerSignIn)
		return
	}
	if !p.storeOK(w, "reset second factors", err) {
		return
	}
	if !p.storeOK(w, "revoke sessions", p.Store.RevokeSessions(r.Context(), t.Username, "")) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
