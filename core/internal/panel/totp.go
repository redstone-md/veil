package panel

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/hotp"
	"github.com/pquerna/otp/totp"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// TOTP parameters (RFC 6238): what every authenticator app supports.
// totpSkew accepts the code of the step before and after the current one,
// for clock drift and a code typed at the end of its step.
const (
	totpPeriod        = 30
	totpSkew          = 1
	recoveryCodeCount = 10
)

var totpOpts = hotp.ValidateOpts{Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1}

// newTOTPKey makes a random 160-bit secret and its otpauth:// URI.
func newTOTPKey(account string) (*otp.Key, error) {
	return totp.Generate(totp.GenerateOpts{
		Issuer: "Veil", AccountName: account, Period: totpPeriod, SecretSize: 20,
		Digits: totpOpts.Digits, Algorithm: totpOpts.Algorithm,
	})
}

// matchTOTP returns the time step whose code code is, among the steps
// around now that come after the step after (the last one used), or false.
// Every candidate is compared, in constant time, so timing reveals nothing
// of which step matched.
func matchTOTP(secret, code string, now time.Time, after int64) (int64, bool) {
	if !isTOTPCode(code) {
		return 0, false
	}
	var found int64
	current := now.Unix() / totpPeriod
	for step := current - totpSkew; step <= current+totpSkew; step++ {
		want, err := hotp.GenerateCodeCustom(secret, uint64(step), totpOpts)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 && step > after && found == 0 {
			found = step
		}
	}
	return found, found != 0
}

// isTOTPCode reports whether s is six digits.
func isTOTPCode(s string) bool {
	if len(s) != 6 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// recoveryEncoding writes recovery codes in lowercase base32 without
// padding. Its alphabet has no 0, 1, 8 or 9, so o/0 and l/1 cannot be
// mistaken for each other.
var recoveryEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// newRecoveryCodes makes recoveryCodeCount codes of 80 random bits, shown
// as xxxx-xxxx-xxxx-xxxx. The store keeps their SHA-256: at 80 bits a
// stolen hash cannot be searched back to its code.
func newRecoveryCodes() ([]string, error) {
	out := make([]string, recoveryCodeCount)
	for i := range out {
		var b [10]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, fmt.Errorf("generate recovery code: %w", err)
		}
		s := recoveryEncoding.EncodeToString(b[:])
		out[i] = s[0:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:16]
	}
	return out, nil
}

// normalizeCode drops the spaces and dashes people type or paste with a
// code, and lowercases it.
func normalizeCode(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "", "\t", "").Replace(s))
}

func normalizeCodes(codes []string) []string {
	out := make([]string, len(codes))
	for i, c := range codes {
		out[i] = normalizeCode(c)
	}
	return out
}

// errNoTOTP: the admin has no TOTP secret turned on.
var errNoTOTP = errors.New("panel: two-step verification is off")

// checkTOTP accepts admin's current TOTP code once: a code whose step was
// used already is refused like a wrong one. It reports whether the code
// passed; an admin without TOTP is errNoTOTP.
func (p *Panel) checkTOTP(ctx context.Context, admin, code string) (bool, error) {
	t, err := p.Store.GetTOTP(ctx, admin)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !t.Enabled) {
		return false, errNoTOTP
	}
	if err != nil {
		return false, err
	}
	secret, err := Unseal(p.Secret, t.SecretSealed)
	if err != nil {
		return false, err
	}
	step, ok := matchTOTP(string(secret), normalizeCode(code), p.now(), t.LastStep)
	if !ok {
		return false, nil
	}
	return p.Store.UseTOTPStep(ctx, admin, step)
}

// checkCode accepts a TOTP code or, failing that, one of admin's recovery
// codes, and returns the sign-in method it stands for ("" when wrong).
// Recovery codes exist only with TOTP, so an admin without it has none.
func (p *Panel) checkCode(ctx context.Context, admin, code string) (string, error) {
	ok, err := p.checkTOTP(ctx, admin, code)
	switch {
	case errors.Is(err, errNoTOTP):
		return "", nil
	case err != nil:
		return "", err
	case ok:
		return methodTOTP, nil
	case isTOTPCode(normalizeCode(code)):
		return "", nil
	}
	used, err := p.Store.UseRecoveryCode(ctx, admin, normalizeCode(code), p.now())
	if err != nil || !used {
		return "", err
	}
	return methodRecovery, nil
}
