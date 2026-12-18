package store

import (
	"context"
	"errors"
	"fmt"
)

// ErrLastFactor refuses to remove an admin's last second factor while the
// panel requires one.
var ErrLastFactor = errors.New("panel store: the panel requires a second factor")

// RemovePasskey removes admin's passkey id, or answers ErrNotFound. In the
// same transaction it keeps guard and, while the panel requires a second
// factor, one of admin's factors (ErrLastFactor), so two removals at once
// cannot both take what the other counted on.
func (s *Store) RemovePasskey(ctx context.Context, admin, id string, guard PasswordlessGuard) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM admin_passkeys WHERE admin = ? AND id = ?`, admin, id)
		if err != nil {
			return fmt.Errorf("panel store: delete passkey: %w", err)
		}
		if err := notFoundIfZero(res); err != nil {
			return err
		}
		if err := keepFactor(ctx, tx, admin); err != nil {
			return err
		}
		return guard.check(ctx, tx)
	})
}

// RemoveTOTP removes admin's TOTP secret and recovery codes. As
// RemovePasskey, it keeps one of admin's factors while the panel requires
// one (ErrLastFactor).
func (s *Store) RemoveTOTP(ctx context.Context, admin string) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		for _, q := range []string{`DELETE FROM admin_totp WHERE admin = ?`, `DELETE FROM admin_recovery_codes WHERE admin = ?`} {
			if _, err := tx.ExecContext(ctx, q, admin); err != nil {
				return fmt.Errorf("panel store: disable totp: %w", err)
			}
		}
		return keepFactor(ctx, tx, admin)
	})
}

// keepFactor returns ErrLastFactor, which rolls back the transaction it
// runs in, when the panel requires a second factor and admin has none
// left.
func keepFactor(ctx context.Context, tx *sqlTx, admin string) error {
	required, err := intSetting(ctx, tx, "require_2fa", 0)
	if err != nil || required == 0 {
		return err
	}
	var left bool
	if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM admin_totp WHERE admin = ? AND enabled = 1)
    OR EXISTS (SELECT 1 FROM admin_passkeys WHERE admin = ?)`, admin, admin).Scan(&left); err != nil {
		return fmt.Errorf("panel store: read second factors: %w", err)
	}
	if !left {
		return ErrLastFactor
	}
	return nil
}
