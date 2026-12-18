package panel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// WebAuthn ceremonies live as challenges for ceremonyTTL.
const (
	ceremonyTTL      = 5 * time.Minute
	registerKind     = "passkey_register"
	maxPasskeyName   = 64
	errNoPasskeys    = "passkeys_unavailable"
	errBadPasskey    = "bad_passkey"
	errPasskeyName   = "bad_passkey_name"
	errTooMany       = "too_many_passkeys"
	errPasskeyExists = "passkey_exists"
)

// webAuthnUser is an admin as the WebAuthn library sees them.
type webAuthnUser struct {
	handle []byte
	name   string
	creds  []webauthn.Credential
}

func (u webAuthnUser) WebAuthnID() []byte                         { return u.handle }
func (u webAuthnUser) WebAuthnName() string                       { return u.name }
func (u webAuthnUser) WebAuthnDisplayName() string                { return u.name }
func (u webAuthnUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

// loadWebAuthnUser returns admin with their handle and passkeys.
func (p *Panel) loadWebAuthnUser(r *http.Request, admin string) (webAuthnUser, error) {
	handle, err := p.Store.WebAuthnHandle(r.Context(), admin)
	if err != nil {
		return webAuthnUser{}, fmt.Errorf("webauthn handle of %s: %w", admin, err)
	}
	keys, err := p.Store.Passkeys(r.Context(), admin)
	if err != nil {
		return webAuthnUser{}, fmt.Errorf("passkeys of %s: %w", admin, err)
	}
	u := webAuthnUser{handle: handle, name: admin}
	for _, k := range keys {
		var c webauthn.Credential
		if err := json.Unmarshal(k.Credential, &c); err != nil {
			return webAuthnUser{}, fmt.Errorf("decode passkey %s of %s: %w", k.ID, admin, err)
		}
		u.creds = append(u.creds, c)
	}
	return u, nil
}

// ceremonyView starts a WebAuthn ceremony in the browser: the options for
// navigator.credentials and the token that finishes it.
type ceremonyView struct {
	Ceremony string `json:"ceremony"`
	Options  any    `json:"options"`
}

// saveCeremony stores the library's session data of a ceremony as a
// challenge of kind for admin and answers its token with options.
func (p *Panel) saveCeremony(w http.ResponseWriter, r *http.Request, kind, admin string, session *webauthn.SessionData, options any) {
	data, err := json.Marshal(session)
	if err != nil {
		p.fail(w, "encode ceremony", err)
		return
	}
	now := p.now()
	token, err := p.Store.NewChallenge(r.Context(), store.Challenge{Kind: kind, Admin: admin, Data: data}, now, now.Add(ceremonyTTL))
	if err != nil {
		p.fail(w, "save ceremony", err)
		return
	}
	skipAudit(r)
	writeJSON(w, http.StatusOK, ceremonyView{token, options})
}

// handleBeginPasskey is POST /api/me/passkeys/begin: the options to create
// a passkey for the caller. A discoverable credential is asked for, so the
// passkey can also sign in without a password; user verification is
// preferred, and asked for again when it signs in alone.
func (p *Panel) handleBeginPasskey(w http.ResponseWriter, r *http.Request) {
	if !p.recent(w, r) {
		return
	}
	rp, err := p.relyingParty()
	if err != nil {
		writeError(w, http.StatusConflict, errNoPasskeys)
		return
	}
	admin := principalFrom(r.Context()).Admin
	u, err := p.loadWebAuthnUser(r, admin)
	if err != nil {
		p.fail(w, "load passkeys", err)
		return
	}
	var exclude []protocol.CredentialDescriptor
	for _, c := range u.creds {
		exclude = append(exclude, c.Descriptor())
	}
	creation, session, err := rp.BeginRegistration(u,
		webauthn.WithExclusions(exclude),
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementPreferred, UserVerification: protocol.VerificationPreferred,
		}))
	if err != nil {
		p.fail(w, "begin passkey registration", err)
		return
	}
	p.saveCeremony(w, r, registerKind, admin, session, creation.Response)
}

// handleAddPasskey is POST /api/me/passkeys: the browser's new credential
// for the ceremony begun above. It is verified and stored under name. An
// enrollment session becomes a full one.
func (p *Panel) handleAddPasskey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ceremony   string          `json:"ceremony"`
		Name       string          `json:"name"`
		Credential json.RawMessage `json:"credential"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyName {
		writeError(w, http.StatusBadRequest, errPasskeyName)
		return
	}
	ctx, admin := r.Context(), principalFrom(r.Context()).Admin
	rp, err := p.relyingParty()
	if err != nil {
		writeError(w, http.StatusConflict, errNoPasskeys)
		return
	}
	c, err := p.Store.TakeChallenge(ctx, req.Ceremony, registerKind, p.now())
	if errors.Is(err, store.ErrNotFound) || (err == nil && c.Admin != admin) {
		writeError(w, http.StatusBadRequest, errStepExpired)
		return
	}
	if !p.storeOK(w, "take ceremony", err) {
		return
	}
	var session webauthn.SessionData
	if err := json.Unmarshal(c.Data, &session); err != nil {
		p.fail(w, "decode ceremony", err)
		return
	}
	u, err := p.loadWebAuthnUser(r, admin)
	if err != nil {
		p.fail(w, "load passkeys", err)
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(req.Credential)
	var cred *webauthn.Credential
	if err == nil {
		cred, err = rp.CreateCredential(u, session, parsed)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, errBadPasskey)
		return
	}
	record, err := json.Marshal(cred)
	if err != nil {
		p.fail(w, "encode passkey", err)
		return
	}
	pk, err := p.Store.AddPasskey(ctx, store.Passkey{Admin: admin, CredentialID: cred.ID, Name: name, Credential: record}, p.now())
	switch {
	case errors.Is(err, store.ErrTooManyPasskeys):
		writeError(w, http.StatusConflict, errTooMany)
		return
	case errors.Is(err, store.ErrDuplicateKey):
		writeError(w, http.StatusConflict, errPasskeyExists)
		return
	case !p.storeOK(w, "add passkey", err):
		return
	}
	auditTarget(r, "passkey", pk.ID, pk.Name)
	if !p.upgradeSession(w, r) {
		return
	}
	writeJSON(w, http.StatusCreated, toPasskeyView(pk))
}

// handleDeletePasskey is DELETE /api/me/passkeys/{id}. The last second
// factor cannot go while the panel requires one, nor the last way an
// owner signs in while passwords are off.
func (p *Panel) handleDeletePasskey(w http.ResponseWriter, r *http.Request) {
	if !p.recent(w, r) {
		return
	}
	ctx, admin := r.Context(), principalFrom(r.Context()).Admin
	f, err := p.Store.SecondFactorsOf(ctx, admin)
	if err != nil {
		p.fail(w, "read second factors", err)
		return
	}
	if !p.factorMayGo(w, r, f.TOTP || f.Passkeys > 1) {
		return
	}
	guard, err := p.passwordlessGuard(ctx)
	if err != nil {
		p.fail(w, "read sign-in settings", err)
		return
	}
	err = p.Store.DeletePasskey(ctx, admin, r.PathValue("id"), guard)
	if errors.Is(err, store.ErrNoOwnerSignIn) {
		writeError(w, http.StatusConflict, errNoOwnerSignIn)
		return
	}
	if p.storeOK(w, "delete passkey", err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// passkeyView is a passkey as the console lists it.
type passkeyView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
	LastUsed  *int64 `json:"last_used,omitempty"`
}

func toPasskeyView(k store.Passkey) passkeyView {
	return passkeyView{k.ID, k.Name, k.CreatedAt.Unix(), unixPtr(k.LastUsed)}
}
