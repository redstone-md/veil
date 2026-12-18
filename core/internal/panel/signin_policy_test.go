package panel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// putSignIn saves the sign-in policy with no identity provider and
// returns the status.
func (f *apiFixture) putSignIn(t *testing.T, require2FA, passwordLogin bool) int {
	t.Helper()
	rec := f.call("PUT", "/api/auth/settings", map[string]any{
		"require_2fa": require2FA, "password_login": passwordLogin, "oidc": map[string]any{"enabled": false},
	})
	return rec.Code
}

// When the panel requires a second factor, an admin without one gets a
// session that can only set one up; setting it up makes it a full session.
func TestRequiredSecondFactorForcesEnrollment(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	if code := f.putSignIn(t, true, true); code != http.StatusConflict {
		t.Fatalf("require 2FA without one of my own: %d, want 409", code)
	}
	f.enrollTOTP(t)
	ops := f.signIn(t, "ops", authz.RoleAdmin) // a full session from before the policy
	if code := f.putSignIn(t, true, true); code != http.StatusOK {
		t.Fatalf("require 2FA: %d", code)
	}
	if rec := f.request("GET", "/api/users", nil, ops); rec.Code != http.StatusUnauthorized {
		t.Fatalf("session without a second factor survived the policy: %d", rec.Code)
	}

	rec := f.request("POST", "/api/login", map[string]string{"username": "ops", "password": "password1"})
	enroll := cookieFrom(rec, sessionCookie)
	if rec.Code != http.StatusOK || enroll == nil {
		t.Fatalf("password sign-in: %d", rec.Code)
	}
	if rec := f.request("GET", "/api/users", nil, enroll); rec.Code != http.StatusForbidden {
		t.Fatalf("enrollment session read users: %d", rec.Code)
	}
	scrape := httptest.NewRequest("GET", metricsPath, nil)
	scrape.AddCookie(enroll)
	scraped := httptest.NewRecorder()
	f.p.metricsHandler().ServeHTTP(scraped, scrape)
	if scraped.Code != http.StatusForbidden {
		t.Fatalf("enrollment session scraped metrics: %d", scraped.Code)
	}
	var me meView
	mustDecode(t, f.request("GET", "/api/me", nil, enroll), http.StatusOK, &me)
	if !me.EnrollmentRequired {
		t.Fatal("me does not say enrollment is required")
	}
	var setup totpSetupView
	mustDecode(t, f.request("POST", "/api/me/2fa/totp", nil, enroll), http.StatusOK, &setup)
	code, _ := totp.GenerateCode(setup.Secret, f.now)
	rec = f.request("POST", "/api/me/2fa/totp/confirm", map[string]string{"code": code}, enroll)
	full := cookieFrom(rec, sessionCookie)
	if rec.Code != http.StatusOK || full == nil {
		t.Fatalf("confirm: %d", rec.Code)
	}
	if rec := f.request("GET", "/api/users", nil, full); rec.Code != http.StatusOK {
		t.Fatalf("full session after enrolling: %d", rec.Code)
	}
	if rec := f.request("GET", "/api/me", nil, enroll); rec.Code != http.StatusUnauthorized {
		t.Fatalf("the enrollment session outlived enrolling: %d", rec.Code)
	}
	f.now = f.now.Add(totpPeriod * time.Second)
	code, _ = totp.GenerateCode(setup.Secret, f.now)
	if rec := f.request("POST", "/api/me/2fa/totp/disable", map[string]string{"password": "password1", "code": code}, full); rec.Code != http.StatusConflict {
		t.Fatalf("the only second factor while the panel requires one: %d, want 409", rec.Code)
	}
}

// Password sign-in can be turned off only once an owner can sign in
// another way; then a password is refused before it is checked.
func TestPasswordLoginOffNeedsAnotherWayIn(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	if code := f.putSignIn(t, false, false); code != http.StatusConflict {
		t.Fatalf("passwords off with no other way in: %d, want 409", code)
	}
	pk := store.Passkey{Admin: "root", CredentialID: []byte{9}, Name: "key", Credential: []byte("{}")}
	if _, err := f.p.Store.AddPasskey(context.Background(), pk, f.now); err != nil {
		t.Fatal(err)
	}
	if code := f.putSignIn(t, false, false); code != http.StatusOK {
		t.Fatalf("passwords off: %d", code)
	}
	rec := f.request("POST", "/api/login", map[string]string{"username": "root", "password": "hunter2"})
	if rec.Code != http.StatusForbidden || cookieFrom(rec, sessionCookie) != nil {
		t.Fatalf("password sign-in while off: %d", rec.Code)
	}
	if err := f.p.Store.AllowPasswordLogin(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.cookie = nil
	if rec := f.request("POST", "/api/login", map[string]string{"username": "root", "password": "hunter2"}); rec.Code != http.StatusOK {
		t.Fatalf("after the break-glass: %d, want the second step", rec.Code)
	}
}

// An owner resets another admin's second factors; an admin may not.
func TestOwnerResetsTwoStepVerification(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	ctx := context.Background()
	admin := f.signIn(t, "lead", authz.RoleAdmin)
	if err := f.p.Store.CreateAdmin(ctx, "ops", "password1", authz.RoleOperator); err != nil {
		t.Fatal(err)
	}
	if err := f.p.Store.StartTOTP(ctx, "ops", []byte("x"), f.now); err != nil {
		t.Fatal(err)
	}
	if err := f.p.Store.ConfirmTOTP(ctx, "ops", 1, nil); err != nil {
		t.Fatal(err)
	}
	if rec := f.request("POST", "/api/admins/ops/2fa/reset", nil, admin); rec.Code != http.StatusForbidden {
		t.Fatalf("admin reset: %d, want 403", rec.Code)
	}
	var list []adminView
	mustDecode(t, f.call("GET", "/api/admins", nil), http.StatusOK, &list)
	for _, a := range list {
		if a.Username == "ops" && !a.TOTP {
			t.Fatal("the list does not show the admin's TOTP")
		}
	}
	if rec := f.call("POST", "/api/admins/ops/2fa/reset", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("owner reset: %d", rec.Code)
	}
	if fs, _ := f.p.Store.SecondFactorsOf(ctx, "ops"); fs.Any() {
		t.Fatalf("factors left: %+v", fs)
	}
	if page := f.audit(t, "action=admin.2fa_reset"); len(page.Items) != 1 {
		t.Fatalf("reset entries = %+v", page.Items)
	}
}

// Adding a sign-in method needs a recent sign-in, so a session token
// stolen later cannot add a way in.
func TestNewFactorNeedsRecentSignIn(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	f.now = f.now.Add(recentSignIn + time.Minute)
	rec := f.call("POST", "/api/me/2fa/totp", nil)
	var body map[string]string
	mustDecode(t, rec, http.StatusForbidden, &body)
	if body["error"] != errReauth {
		t.Fatalf("error %q", body["error"])
	}
}

// While password sign-in is off, the last owner who can sign in otherwise
// can be neither demoted, disabled nor removed.
func TestPasswordlessOwnerStays(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	ctx := context.Background()
	if err := f.p.Store.CreateAdmin(ctx, "co", "password1", authz.RoleOwner); err != nil {
		t.Fatal(err)
	}
	pk := store.Passkey{Admin: "co", CredentialID: []byte{7}, Name: "key", Credential: []byte("{}")}
	if _, err := f.p.Store.AddPasskey(ctx, pk, f.now); err != nil {
		t.Fatal(err)
	}
	if code := f.putSignIn(t, false, false); code != http.StatusOK {
		t.Fatalf("passwords off: %d", code)
	}
	for what, rec := range map[string]*httptest.ResponseRecorder{
		"demote":  f.call("PATCH", "/api/admins/co", map[string]any{"role": "admin"}),
		"disable": f.call("PATCH", "/api/admins/co", map[string]any{"disabled": true}),
		"delete":  f.call("DELETE", "/api/admins/co", nil),
	} {
		var body map[string]string
		mustDecode(t, rec, http.StatusConflict, &body)
		if body["error"] != errNoOwnerSignIn {
			t.Errorf("%s: error %q, want %s", what, body["error"], errNoOwnerSignIn)
		}
	}
	if a, err := f.p.Store.GetAdmin(ctx, "co"); err != nil || a.Role != authz.RoleOwner || a.Disabled {
		t.Fatalf("owner changed: %+v %v", a, err)
	}
	pk.Admin, pk.CredentialID = "root", []byte{8}
	if _, err := f.p.Store.AddPasskey(ctx, pk, f.now); err != nil {
		t.Fatal(err)
	}
	if rec := f.call("PATCH", "/api/admins/co", map[string]any{"role": "admin"}); rec.Code != http.StatusOK {
		t.Fatalf("demote with another owner's passkey: %d", rec.Code)
	}
}

// While the panel requires a second factor, an admin's last one cannot
// go; one of two can.
func TestRequiredSecondFactorKeepsTheLast(t *testing.T) {
	noDelay(t)
	f := newAPIFixture(t)
	f.p.ConsoleURL = testConsole
	f.login(t)
	f.addSoftKey(t)
	secret, _ := f.enrollTOTP(t)
	if code := f.putSignIn(t, true, true); code != http.StatusOK {
		t.Fatalf("require 2FA: %d", code)
	}
	if rec := f.call("POST", "/api/me/2fa/totp/disable", map[string]string{"password": "hunter2", "code": f.totpCode(t, secret)}); rec.Code != http.StatusNoContent {
		t.Fatalf("disable TOTP with a passkey left: %d %s", rec.Code, rec.Body)
	}
	var me mySignInView
	mustDecode(t, f.call("GET", "/api/me/2fa", nil), http.StatusOK, &me)
	var body map[string]string
	mustDecode(t, f.call("DELETE", "/api/me/passkeys/"+me.Passkeys[0].ID, nil), http.StatusConflict, &body)
	if body["error"] != errFactorRequired {
		t.Fatalf("last factor: %v", body)
	}
}
