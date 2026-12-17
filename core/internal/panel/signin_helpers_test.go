package panel

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

// request sends a JSON request with the given cookies (nil ones skipped).
func (f *apiFixture) request(method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	var rd bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = *bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, &rd)
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(c)
		}
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

// cookieFrom returns the cookie name the answer set, or nil.
func cookieFrom(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name && c.MaxAge >= 0 {
			return c
		}
	}
	return nil
}

// totpCode is the code of secret at the fixture's clock.
func (f *apiFixture) totpCode(t *testing.T, secret string) string {
	t.Helper()
	code, err := totp.GenerateCode(secret, f.now)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// enrollTOTP turns TOTP on for the signed-in fixture admin and returns the
// secret and recovery codes; the clock then moves to the next time step,
// so the confirming code is not the next one asked for.
func (f *apiFixture) enrollTOTP(t *testing.T) (string, []string) {
	t.Helper()
	var setup totpSetupView
	mustDecode(t, f.call("POST", "/api/me/2fa/totp", nil), http.StatusOK, &setup)
	var ans struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	mustDecode(t, f.call("POST", "/api/me/2fa/totp/confirm", map[string]string{"code": f.totpCode(t, setup.Secret)}),
		http.StatusOK, &ans)
	f.now = f.now.Add(totpPeriod * time.Second)
	return setup.Secret, ans.RecoveryCodes
}

// passwordStep signs in root with the password and returns the
// second-step cookie the answer must set.
func (f *apiFixture) passwordStep(t *testing.T) *http.Cookie {
	t.Helper()
	rec := f.request("POST", "/api/login", map[string]string{"username": "root", "password": "hunter2"})
	var step secondStepView
	mustDecode(t, rec, http.StatusOK, &step)
	c := cookieFrom(rec, mfaCookie)
	if step.Next != "2fa" || c == nil || !c.HttpOnly || c.Path != authPath {
		t.Fatalf("password step = %+v, cookie %+v", step, c)
	}
	return c
}

// noDelay drops the failed sign-in delay for the test.
func noDelay(t *testing.T) {
	failedLoginDelay = 0
	t.Cleanup(func() { failedLoginDelay = time.Second })
}
