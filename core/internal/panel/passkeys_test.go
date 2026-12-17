package panel

import (
	"encoding/json"
	"net/http"
	"testing"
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
