package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

const testConsole = "https://panel.example"

// addSoftKey registers a software passkey for the signed-in fixture admin.
func (f *apiFixture) addSoftKey(t *testing.T) *softKey {
	t.Helper()
	key := newSoftKey(t, testConsole)
	var c struct {
		Ceremony string          `json:"ceremony"`
		Options  json.RawMessage `json:"options"`
	}
	mustDecode(t, f.call("POST", "/api/me/passkeys/begin", nil), http.StatusOK, &c)
	var pk passkeyView
	mustDecode(t, f.call("POST", "/api/me/passkeys", map[string]any{
		"ceremony": c.Ceremony, "name": "Laptop", "credential": key.create(t, c.Options),
	}), http.StatusCreated, &pk)
	if pk.Name != "Laptop" {
		t.Fatalf("passkey = %+v", pk)
	}
	return key
}

// passkeySignIn runs a passkey sign-in with the given cookies and returns
// the answer to its finish.
func (f *apiFixture) passkeySignIn(t *testing.T, key *softKey, cookies ...*http.Cookie) (*http.Cookie, int) {
	t.Helper()
	var c struct {
		Ceremony string          `json:"ceremony"`
		Options  json.RawMessage `json:"options"`
	}
	mustDecode(t, f.request("POST", "/api/auth/passkey/begin", nil, cookies...), http.StatusOK, &c)
	rec := f.request("POST", "/api/auth/passkey", map[string]any{"ceremony": c.Ceremony, "credential": key.get(t, c.Options)}, cookies...)
	return cookieFrom(rec, sessionCookie), rec.Code
}

// A registered passkey signs in on its own, discovered by its user
// handle; a copy whose signature counter went backwards is refused.
func TestPasskeyPasswordlessSignIn(t *testing.T) {
	noDelay(t)
	f := newAPIFixture(t)
	f.p.ConsoleURL = testConsole
	f.login(t)
	key := f.addSoftKey(t)

	session, code := f.passkeySignIn(t, key)
	if code != http.StatusNoContent || session == nil {
		t.Fatalf("passkey sign-in: %d", code)
	}
	var me meView
	mustDecode(t, f.request("GET", "/api/me", nil, session), http.StatusOK, &me)
	if me.Username != "root" {
		t.Fatalf("signed in as %q", me.Username)
	}
	key.count = 0 // a clone that has not seen the last sign-in
	if _, code := f.passkeySignIn(t, key); code != http.StatusUnauthorized {
		t.Fatalf("cloned passkey: %d, want 401", code)
	}
	page := f.audit(t, "action=auth.login")
	var detail struct{ Method string }
	if len(page.Items) < 2 || json.Unmarshal(page.Items[0].Detail, &detail) != nil || detail.Method != methodPasskey {
		t.Fatalf("login entries = %+v", page.Items)
	}
}

// After a right password, a passkey of that admin is the second factor.
func TestPasskeyAsSecondFactor(t *testing.T) {
	noDelay(t)
	f := newAPIFixture(t)
	f.p.ConsoleURL = testConsole
	f.login(t)
	key := f.addSoftKey(t)

	rec := f.request("POST", "/api/login", map[string]string{"username": "root", "password": "hunter2"})
	var step secondStepView
	mustDecode(t, rec, http.StatusOK, &step)
	if !step.Passkey || step.TOTP {
		t.Fatalf("second step = %+v", step)
	}
	mfa := cookieFrom(rec, mfaCookie)
	session, code := f.passkeySignIn(t, key, mfa)
	if code != http.StatusNoContent || session == nil {
		t.Fatalf("passkey after the password: %d", code)
	}
	// The second step is spent with the sign-in.
	if rec := f.request("POST", "/api/auth/2fa", map[string]string{"code": "123456"}, mfa); rec.Code != http.StatusUnauthorized {
		t.Fatalf("second step after the passkey: %d", rec.Code)
	}
}

// Without an https:// console (or localhost) browsers refuse WebAuthn, so
// the panel does not offer passkeys.
func TestPasskeysNeedASecureConsole(t *testing.T) {
	f := newAPIFixture(t)
	f.p.ConsoleURL = "http://192.0.2.10:8080"
	f.login(t)
	if rec := f.call("POST", "/api/me/passkeys/begin", nil); rec.Code != http.StatusConflict {
		t.Fatalf("begin on plain HTTP: %d, want 409", rec.Code)
	}
	var methods map[string]any
	mustDecode(t, f.call("GET", "/api/auth/methods", nil), http.StatusOK, &methods)
	if methods["passkey"] != false || methods["password"] != true {
		t.Fatalf("methods = %v", methods)
	}
}

// A passkey sign-in that fails on the server's side, here a stored
// passkey that cannot be read, is a server error: not a wrong passkey,
// not a guess and not a failed sign-in in the audit log.
func TestPasskeySignInStoreFailureIsNotAGuess(t *testing.T) {
	noDelay(t)
	f := newAPIFixture(t)
	f.p.ConsoleURL = testConsole
	f.login(t)
	key := f.addSoftKey(t)
	type ceremony struct {
		Ceremony string          `json:"ceremony"`
		Options  json.RawMessage `json:"options"`
	}
	mfa := f.passwordStep(t)
	begun := map[string][]*http.Cookie{"passwordless": nil, "second factor": {mfa}}
	ceremonies := map[string]ceremony{}
	for name, cookies := range begun {
		var c ceremony
		mustDecode(t, f.request("POST", "/api/auth/passkey/begin", nil, cookies...), http.StatusOK, &c)
		ceremonies[name] = c
	}
	bad := store.Passkey{Admin: "root", CredentialID: []byte("unreadable"), Name: "Broken", Credential: []byte("{")}
	if _, err := f.p.Store.AddPasskey(context.Background(), bad, f.now); err != nil {
		t.Fatal(err)
	}
	for name, cookies := range begun {
		c := ceremonies[name]
		rec := f.request("POST", "/api/auth/passkey", map[string]any{"ceremony": c.Ceremony, "credential": key.get(t, c.Options)}, cookies...)
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s: %d, want 500", name, rec.Code)
		}
	}
	if got := f.p.pace.tokens; got != loginFailBurst {
		t.Errorf("pace holds %v tokens, want the full %v", got, float64(loginFailBurst))
	}
	if page := f.audit(t, "action="+actionLoginFailed); len(page.Items) != 0 {
		t.Errorf("failed sign-ins recorded: %+v", page.Items)
	}
}
