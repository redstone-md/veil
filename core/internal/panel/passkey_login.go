package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// loginKind is the challenge of a passkey sign-in. Its Admin is set when
// the passkey is the second factor after a password, and empty when it
// signs in on its own.
const loginKind = "passkey_login"

// handleBeginPasskeyLogin is POST /api/auth/passkey/begin. After a right
// password (the second-step cookie) it asks for one of that admin's
// passkeys; otherwise for any discoverable passkey of this panel, with
// user verification required, since the passkey is then the only factor.
func (p *Panel) handleBeginPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	if !p.limitStart(w, r) {
		return
	}
	rp, err := p.relyingParty()
	if err != nil {
		writeError(w, http.StatusConflict, errNoPasskeys)
		return
	}
	var admin string
	if token := cookieValue(r, mfaCookie); token != "" {
		step, err := p.Store.PeekChallenge(r.Context(), token, mfaKind, p.now())
		if !p.challengeOK(w, err) {
			return
		}
		admin = step.Admin
	}
	var (
		assertion *protocol.CredentialAssertion
		session   *webauthn.SessionData
	)
	if admin != "" {
		u, err := p.loadWebAuthnUser(r, admin)
		if err != nil {
			p.fail(w, "load passkeys", err)
			return
		}
		assertion, session, err = rp.BeginLogin(u, webauthn.WithUserVerification(protocol.VerificationPreferred))
		if err != nil {
			writeError(w, http.StatusConflict, errNoPasskeys)
			return
		}
	} else if assertion, session, err = rp.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired)); err != nil {
		p.fail(w, "begin passkey sign-in", err)
		return
	}
	p.saveCeremony(w, r, loginKind, admin, session, assertion.Response)
}

// passkeyAssertion is the body of POST /api/auth/passkey: the ceremony
// and the browser's assertion, as WebAuthn's JSON.
type passkeyAssertion struct {
	Ceremony   string          `json:"ceremony"`
	Credential json.RawMessage `json:"credential"`
}

// handleFinishPasskeyLogin is POST /api/auth/passkey: the browser's
// assertion for the ceremony begun above. It takes the sign-in limits
// like a password. A passkey whose signature counter went backwards may
// be a clone and is refused.
func (p *Panel) handleFinishPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	var req passkeyAssertion
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	rp, err := p.relyingParty()
	if err != nil {
		writeError(w, http.StatusConflict, errNoPasskeys)
		return
	}
	a, ok := p.beginAttempt(w, r)
	if !ok {
		return
	}
	c, err := p.Store.TakeChallenge(ctx, req.Ceremony, loginKind, p.now())
	if !p.challengeOK(w, err) {
		a.notAGuess()
		return
	}
	var session webauthn.SessionData
	if err := json.Unmarshal(c.Data, &session); err != nil {
		a.notAGuess()
		p.fail(w, "decode ceremony", err)
		return
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(req.Credential)
	if err != nil {
		a.failed(w, errBadPasskey)
		return
	}
	user, cred, err := p.validatePasskey(r, rp, c.Admin, session, parsed)
	if err != nil && !errors.Is(err, errPasskeyRefused) {
		a.notAGuess()
		p.fail(w, "check passkey", err)
		return
	}
	if err != nil || cred.Authenticator.CloneWarning {
		auditTarget(r, "admin", user.name, "")
		auditActor(r, user.name)
		auditEvent(r, actionLoginFailed)
		a.failed(w, errBadPasskey)
		return
	}
	record, err := json.Marshal(cred)
	if err == nil {
		err = p.Store.UsePasskey(ctx, user.name, cred.ID, record, p.now())
	}
	if err != nil {
		a.notAGuess()
		p.fail(w, "record passkey use", err)
		return
	}
	if c.Admin != "" {
		// The second factor after a password: end that step too.
		p.finishSecondStep(w, r, a, cookieValue(r, mfaCookie), c.Admin, methodPasskey2)
		return
	}
	admin, err := p.Store.GetAdmin(ctx, user.name)
	if err != nil {
		a.notAGuess()
		p.fail(w, "get admin", err)
		return
	}
	a.succeeded()
	if p.completeSignIn(w, r, admin, methodPasskey, store.StageFull) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// errPasskeyRefused wraps the reason an assertion did not verify: a
// wrong or unknown passkey, as opposed to a failure to read the stored
// ones.
var errPasskeyRefused = errors.New("panel: passkey refused")

// validatePasskey checks an assertion: against the given admin's passkeys,
// or, when admin is "", against the admin the passkey's user handle names.
// An assertion that does not verify is errPasskeyRefused; any other error
// is the store's.
func (p *Panel) validatePasskey(r *http.Request, rp *webauthn.WebAuthn, admin string, session webauthn.SessionData,
	parsed *protocol.ParsedCredentialAssertionData) (webAuthnUser, *webauthn.Credential, error) {
	if admin != "" {
		u, err := p.loadWebAuthnUser(r, admin)
		if err != nil {
			return u, nil, err
		}
		cred, err := rp.ValidateLogin(u, session, parsed)
		if err != nil {
			return u, nil, fmt.Errorf("%w: %w", errPasskeyRefused, err)
		}
		return u, cred, nil
	}
	// The library hides what the lookup returned, so a store failure is
	// kept aside to tell it from an unknown passkey.
	var (
		found     webAuthnUser
		lookupErr error
	)
	cred, err := rp.ValidateDiscoverableLogin(func(_, handle []byte) (webauthn.User, error) {
		a, err := p.Store.AdminByWebAuthnHandle(r.Context(), handle)
		if errors.Is(err, store.ErrNotFound) {
			return nil, errUnknownPasskey
		}
		if err == nil {
			found, err = p.loadWebAuthnUser(r, a.Username)
		}
		lookupErr = err
		return found, err
	}, session, parsed)
	switch {
	case lookupErr != nil:
		return found, nil, lookupErr
	case err != nil:
		return found, nil, fmt.Errorf("%w: %w", errPasskeyRefused, err)
	}
	return found, cred, nil
}

// errUnknownPasskey: no admin has the user handle a passkey names.
var errUnknownPasskey = errors.New("panel: unknown passkey")
