package panel

import (
	"errors"
	"net/http"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// signInRoutes are the endpoints of the sign-in methods (ADR-0010). The
// sign-in steps are public: each proves on its own who is signing in.
func (p *Panel) signInRoutes() []route {
	self := routeRule{signedIn: true, consoleOnly: true}
	enrolling := routeRule{signedIn: true, consoleOnly: true, enroll: true}
	ownerOnly := routeRule{perm: authz.OwnersManage, consoleOnly: true, panelOnly: true}
	return []route{
		get("/api/auth/methods", p.handleSignInMethods, publicRule, "The sign-in methods the panel offers").returns(signInMethods{}),
		post("/api/auth/2fa", p.handleSecondFactor, publicRule, records("auth.login", "admin"),
			"Finish a sign-in with a TOTP or recovery code").accepts(codeRequest{}).answers(http.StatusNoContent),
		post("/api/auth/passkey/begin", p.handleBeginPasskeyLogin, publicRule, records("auth.passkey_challenge", ""),
			"Start a passkey sign-in").returns(ceremonyView{}),
		post("/api/auth/passkey", p.handleFinishPasskeyLogin, publicRule, records("auth.login", "admin"),
			"Finish a passkey sign-in").accepts(passkeyAssertion{}).answers(http.StatusNoContent),
		post("/api/auth/oidc/start", p.handleOIDCStart, publicRule, records("auth.oidc_start", ""),
			"Start a sign-in at the identity provider").returns(providerRedirect{}),
		// A redirect from the identity provider: a GET, so outside the JSON
		// rule; the state it carries must match the cookie its start set.
		get("/api/auth/oidc/callback", p.handleOIDCCallback, publicRule, "Where the identity provider returns the browser"),
		get("/api/auth/settings", p.handleGetSignInSettings, ownerOnly, "The panel's sign-in settings").
			returns(signInSettingsView{}),
		put("/api/auth/settings", p.handlePutSignInSettings, ownerOnly, records("auth.settings_update", ""),
			"Change the panel's sign-in settings").accepts(signInSettingsView{}).returns(signInSettingsView{}),
		get("/api/me/2fa", p.handleMySignIn, enrolling, "The caller's sign-in methods").returns(mySignInView{}),
		post("/api/me/2fa/totp", p.handleStartTOTP, enrolling, records("auth.2fa_started", "admin"),
			"Start setting up an authenticator app").returns(totpSetupView{}),
		post("/api/me/2fa/totp/confirm", p.handleConfirmTOTP, enrolling, records("auth.2fa_enabled", "admin"),
			"Confirm the authenticator app and answer recovery codes").accepts(codeRequest{}).returns(recoveryCodesView{}),
		post("/api/me/2fa/totp/disable", p.handleDisableTOTP, self, records("auth.2fa_disabled", "admin"),
			"Turn off the caller's authenticator app").accepts(totpDisableRequest{}).answers(http.StatusNoContent),
		post("/api/me/2fa/recovery-codes", p.handleRenewRecoveryCodes, self, records("auth.recovery_codes_renewed", "admin"),
			"Replace the caller's recovery codes").accepts(codeRequest{}).returns(recoveryCodesView{}),
		post("/api/me/passkeys/begin", p.handleBeginPasskey, enrolling, records("auth.passkey_challenge", ""),
			"Start adding a passkey").returns(ceremonyView{}),
		post("/api/me/passkeys", p.handleAddPasskey, enrolling, records("auth.passkey_added", "passkey"),
			"Finish adding a passkey").accepts(passkeyRegistration{}).returns(passkeyView{}).answers(http.StatusCreated),
		del("/api/me/passkeys/{id}", p.handleDeletePasskey, self, records("auth.passkey_removed", "passkey"),
			"Remove one of the caller's passkeys"),
		post("/api/me/oidc/link", p.handleOIDCLink, self, records("auth.oidc_link_start", ""),
			"Start linking an identity-provider account to the caller").returns(providerRedirect{}),
		del("/api/me/oidc/{id}", p.handleOIDCUnlink, self, records("auth.oidc_unlinked", "identity"),
			"Unlink an identity-provider account from the caller"),
		post("/api/admins/{username}/2fa/reset", p.handleResetAdmin2FA, ownerOnly, records("admin.2fa_reset", "admin"),
			"Remove another admin's second factors and end their sessions").answers(http.StatusNoContent),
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
