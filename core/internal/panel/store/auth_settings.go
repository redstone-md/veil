package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// AuthSettings is how admins may sign in. Require2FA makes every admin
// who signs in with a password set up a second factor; PasswordLoginOff
// refuses password sign-ins; OIDC is the identity-provider configuration
// as the panel encodes it (empty when never set), its client secret
// sealed.
type AuthSettings struct {
	Require2FA       bool
	PasswordLoginOff bool
	OIDC             []byte
}

// GetAuthSettings returns the sign-in settings: by default passwords, no
// second factor required, no identity provider.
func (s *Store) GetAuthSettings(ctx context.Context) (AuthSettings, error) {
	var a AuthSettings
	req, err := intSetting(ctx, s.db, "require_2fa", 0)
	if err != nil {
		return a, err
	}
	off, err := intSetting(ctx, s.db, "password_login_off", 0)
	if err != nil {
		return a, err
	}
	var oidc string
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM settings WHERE key = 'oidc'), '')`).
		Scan(&oidc); err != nil {
		return a, fmt.Errorf("panel store: read oidc settings: %w", err)
	}
	a.Require2FA, a.PasswordLoginOff, a.OIDC = req != 0, off != 0, []byte(oidc)
	return a, nil
}

// SetAuthSettings replaces the sign-in settings.
func (s *Store) SetAuthSettings(ctx context.Context, a AuthSettings) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO settings(key, value) VALUES ('require_2fa', ?), ('password_login_off', ?), ('oidc', ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, flag(a.Require2FA), flag(a.PasswordLoginOff), string(a.OIDC))
	if err != nil {
		return fmt.Errorf("panel store: set auth settings: %w", err)
	}
	return nil
}

// AllowPasswordLogin turns password sign-ins back on: the break-glass for
// a panel whose other sign-in methods stopped working.
func (s *Store) AllowPasswordLogin(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO settings(key, value) VALUES ('password_login_off', '0')
ON CONFLICT(key) DO UPDATE SET value = excluded.value`)
	if err != nil {
		return fmt.Errorf("panel store: allow password login: %w", err)
	}
	return nil
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// Factors are the second factors an admin has set up.
type Factors struct {
	TOTP     bool
	Passkeys int
}

// Any reports whether there is at least one.
func (f Factors) Any() bool { return f.TOTP || f.Passkeys > 0 }

// SecondFactors returns the factors of every admin who has one.
func (s *Store) SecondFactors(ctx context.Context) (map[string]Factors, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT admin, 1, 0 FROM admin_totp WHERE enabled = 1
UNION ALL SELECT admin, 0, COUNT(*) FROM admin_passkeys GROUP BY admin`)
	if err != nil {
		return nil, fmt.Errorf("panel store: list second factors: %w", err)
	}
	defer rows.Close()
	out := map[string]Factors{}
	for rows.Next() {
		var (
			admin string
			totp  bool
			n     int
		)
		if err := rows.Scan(&admin, &totp, &n); err != nil {
			return nil, fmt.Errorf("panel store: list second factors: %w", err)
		}
		f := out[admin]
		f.TOTP, f.Passkeys = f.TOTP || totp, f.Passkeys+n
		out[admin] = f
	}
	return out, rows.Err()
}

// SecondFactorsOf returns admin's factors.
func (s *Store) SecondFactorsOf(ctx context.Context, admin string) (Factors, error) {
	var f Factors
	err := s.db.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM admin_totp WHERE admin = ? AND enabled = 1),
       (SELECT COUNT(*) FROM admin_passkeys WHERE admin = ?)`, admin, admin).Scan(&f.TOTP, &f.Passkeys)
	if err != nil {
		return Factors{}, fmt.Errorf("panel store: read second factors: %w", err)
	}
	return f, nil
}

// ResetSecondFactors removes admin's TOTP secret, recovery codes and
// passkeys, within guard.
func (s *Store) ResetSecondFactors(ctx context.Context, admin string, guard PasswordlessGuard) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		for _, t := range []string{"admin_totp", "admin_recovery_codes", "admin_passkeys"} {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+t+` WHERE admin = ?`, admin); err != nil {
				return fmt.Errorf("panel store: reset %s: %w", t, err)
			}
		}
		return guard.check(ctx, tx)
	})
}

// ErrNoOwnerSignIn refuses a change that would leave no enabled owner
// able to sign in while password sign-in is off.
var ErrNoOwnerSignIn = errors.New("panel store: no owner could sign in without a password")

// PasswordlessGuard is what a change to sign-in methods must keep while
// password sign-in is off (Active): an enabled owner with a passkey or an
// identity at Issuer, the enabled identity provider ("" for none).
type PasswordlessGuard struct {
	Active bool
	Issuer string
}

// check returns ErrNoOwnerSignIn when g is active and no owner could sign
// in, which rolls back the transaction it runs in.
func (g PasswordlessGuard) check(ctx context.Context, tx *sqlTx) error {
	if !g.Active {
		return nil
	}
	ok, err := ownerCanSignIn(ctx, tx, g.Issuer)
	if err == nil && !ok {
		err = ErrNoOwnerSignIn
	}
	return err
}

// OwnerCanSignInWithoutPassword reports whether an enabled owner has a
// passkey or, when issuer is not "", an identity at that provider: what
// the panel needs before it stops taking passwords.
func (s *Store) OwnerCanSignInWithoutPassword(ctx context.Context, issuer string) (bool, error) {
	return ownerCanSignIn(ctx, s.db, issuer)
}

func ownerCanSignIn(ctx context.Context, q execer, issuer string) (bool, error) {
	var ok bool
	err := q.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM admins a WHERE a.role = ? AND a.disabled = 0 AND (
    EXISTS (SELECT 1 FROM admin_passkeys p WHERE p.admin = a.username)
    OR (? <> '' AND EXISTS (SELECT 1 FROM admin_identities i WHERE i.admin = a.username AND i.issuer = ?))))`,
		string(authz.RoleOwner), issuer, issuer).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("panel store: check owner sign-in: %w", err)
	}
	return ok, nil
}
