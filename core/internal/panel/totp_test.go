package panel

import (
	"net/http"
	"testing"
	"time"
)

// With TOTP on, a password alone opens no session; the code finishes the
// sign-in once, and the code that confirmed TOTP is not accepted again.
func TestTOTPMakesSignInTwoStep(t *testing.T) {
	noDelay(t)
	f := newAPIFixture(t)
	f.login(t)
	f.now = f.now.Truncate(totpPeriod * time.Second)
	confirmAt := f.now
	secret, codes := f.enrollTOTP(t)
	if len(codes) != recoveryCodeCount {
		t.Fatalf("%d recovery codes, want %d", len(codes), recoveryCodeCount)
	}

	step := f.passwordStep(t)
	if rec := f.request("GET", "/api/me", nil, step); rec.Code != http.StatusUnauthorized {
		t.Fatalf("the second-step cookie opened a session: %d", rec.Code)
	}
	old := f.now
	f.now = confirmAt
	replay := f.totpCode(t, secret)
	f.now = old
	if rec := f.request("POST", "/api/auth/2fa", map[string]string{"code": replay}, step); rec.Code != http.StatusUnauthorized {
		t.Fatalf("replayed confirming code: %d, want 401", rec.Code)
	}
	code := f.totpCode(t, secret)
	rec := f.request("POST", "/api/auth/2fa", map[string]string{"code": code}, step)
	session := cookieFrom(rec, sessionCookie)
	if rec.Code != http.StatusNoContent || session == nil {
		t.Fatalf("code: %d %s", rec.Code, rec.Body)
	}
	if rec := f.request("GET", "/api/me", nil, session); rec.Code != http.StatusOK {
		t.Fatalf("session after the code: %d", rec.Code)
	}
	// The step is spent, and the same code fails in a new one.
	if rec := f.request("POST", "/api/auth/2fa", map[string]string{"code": code}, step); rec.Code != http.StatusUnauthorized {
		t.Fatalf("spent step: %d", rec.Code)
	}
	if rec := f.request("POST", "/api/auth/2fa", map[string]string{"code": code}, f.passwordStep(t)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("code used twice: %d, want 401", rec.Code)
	}
}

func TestRecoveryCodeWorksOnce(t *testing.T) {
	noDelay(t)
	f := newAPIFixture(t)
	f.login(t)
	_, codes := f.enrollTOTP(t)
	for i, want := range []int{http.StatusNoContent, http.StatusUnauthorized} {
		rec := f.request("POST", "/api/auth/2fa", map[string]string{"code": " " + codes[0] + " "}, f.passwordStep(t))
		if rec.Code != want {
			t.Fatalf("use %d of a recovery code: %d, want %d", i+1, rec.Code, want)
		}
	}
	var me mySignInView
	mustDecode(t, f.call("GET", "/api/me/2fa", nil), http.StatusOK, &me)
	if !me.TOTP || me.RecoveryCodesLeft != recoveryCodeCount-1 {
		t.Fatalf("status = %+v", me)
	}
}

// One second step allows mfaMaxTries codes; then it is gone.
func TestSecondStepTriesAreBounded(t *testing.T) {
	noDelay(t)
	f := newAPIFixture(t)
	f.login(t)
	secret, _ := f.enrollTOTP(t)
	step := f.passwordStep(t)
	for range mfaMaxTries - 1 {
		f.request("POST", "/api/auth/2fa", map[string]string{"code": "000000"}, step)
		f.p.logins = loginLimiter{} // the address limit is not what this test is about
	}
	rec := f.request("POST", "/api/auth/2fa", map[string]string{"code": "000000"}, step)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("last try: %d", rec.Code)
	}
	rec = f.request("POST", "/api/auth/2fa", map[string]string{"code": f.totpCode(t, secret)}, step)
	if rec.Code != http.StatusUnauthorized || cookieFrom(rec, sessionCookie) != nil {
		t.Fatalf("right code after the tries ran out: %d", rec.Code)
	}
}

// Turning TOTP off takes the password and a code.
func TestDisableTOTPNeedsPasswordAndCode(t *testing.T) {
	noDelay(t)
	f := newAPIFixture(t)
	f.login(t)
	secret, _ := f.enrollTOTP(t)
	if rec := f.call("POST", "/api/me/2fa/totp/disable", map[string]string{"password": "wrong", "code": f.totpCode(t, secret)}); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	if rec := f.call("POST", "/api/me/2fa/totp/disable", map[string]string{"password": "hunter2", "code": "123456"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong code: %d", rec.Code)
	}
	if rec := f.call("POST", "/api/me/2fa/totp/disable", map[string]string{"password": "hunter2", "code": f.totpCode(t, secret)}); rec.Code != http.StatusNoContent {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}
	f.login(t) // one step again
}

// Codes given to change one's own sign-in take the sign-in limits, so a
// stolen session cannot guess them; renewing recovery codes also needs a
// recent sign-in.
func TestOwnCodeGuessesAreLimited(t *testing.T) {
	noDelay(t)
	f := newAPIFixture(t)
	f.login(t)
	secret, _ := f.enrollTOTP(t)
	last := 0
	for range loginAttemptsPerIP + 1 {
		last = f.call("POST", "/api/me/2fa/recovery-codes", map[string]string{"code": "000000"}).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("guess past the limit: %d, want 429", last)
	}
	f.p.logins = loginLimiter{}
	f.now = f.now.Add(recentSignIn + time.Minute)
	rec := f.call("POST", "/api/me/2fa/recovery-codes", map[string]string{"code": f.totpCode(t, secret)})
	var body map[string]string
	mustDecode(t, rec, http.StatusForbidden, &body)
	if body["error"] != errReauth {
		t.Fatalf("old session: %q", body["error"])
	}
}

// The code that confirms a new TOTP secret is a guess too: a stolen
// session cannot try codes for the pending secret faster than a sign-in.
func TestConfirmTOTPGuessesAreLimited(t *testing.T) {
	noDelay(t)
	f := newAPIFixture(t)
	f.login(t)
	var setup totpSetupView
	mustDecode(t, f.call("POST", "/api/me/2fa/totp", nil), http.StatusOK, &setup)
	last := 0
	for range loginAttemptsPerIP + 1 {
		last = f.call("POST", "/api/me/2fa/totp/confirm", map[string]string{"code": "000000"}).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("guess past the limit: %d, want 429", last)
	}
	f.p.logins = loginLimiter{}
	if rec := f.call("POST", "/api/me/2fa/totp/confirm", map[string]string{"code": f.totpCode(t, setup.Secret)}); rec.Code != http.StatusOK {
		t.Fatalf("right code: %d %s", rec.Code, rec.Body)
	}
}
