package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrTOTPEnabled refuses to start a TOTP enrollment for an admin who has
// TOTP on already: they turn it off first.
var ErrTOTPEnabled = errors.New("panel store: two-step verification is already on")

// TOTP is an admin's authenticator-app secret, sealed by the panel. It is
// pending until a first code confirms it (Enabled false). LastStep is the
// last 30-second time step whose code was accepted: a code is good once.
type TOTP struct {
	SecretSealed []byte
	Enabled      bool
	LastStep     int64
}

// StartTOTP stores a new pending secret for admin, replacing a pending
// one. An admin with TOTP on is ErrTOTPEnabled.
func (s *Store) StartTOTP(ctx context.Context, admin string, sealed []byte, now time.Time) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		var on bool
		err := tx.QueryRowContext(ctx, `SELECT enabled FROM admin_totp WHERE admin = ?`, admin).Scan(&on)
		switch {
		case err == nil && on:
			return ErrTOTPEnabled
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("panel store: read totp: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM admin_totp WHERE admin = ?`, admin); err != nil {
			return fmt.Errorf("panel store: replace totp: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO admin_totp(admin, secret_sealed, enabled, last_step, created_at) VALUES (?, ?, 0, 0, ?)`,
			admin, sealed, now.Unix()); err != nil {
			return fmt.Errorf("panel store: start totp: %w", err)
		}
		return nil
	})
}

// GetTOTP returns admin's secret, pending or on, or ErrNotFound.
func (s *Store) GetTOTP(ctx context.Context, admin string) (TOTP, error) {
	var t TOTP
	err := s.db.QueryRowContext(ctx, `SELECT secret_sealed, enabled, last_step FROM admin_totp WHERE admin = ?`, admin).
		Scan(&t.SecretSealed, &t.Enabled, &t.LastStep)
	if errors.Is(err, sql.ErrNoRows) {
		return TOTP{}, ErrNotFound
	}
	if err != nil {
		return TOTP{}, fmt.Errorf("panel store: read totp: %w", err)
	}
	return t, nil
}

// ConfirmTOTP turns admin's pending secret on, marks step used, and
// replaces their recovery codes with codes. No pending secret is
// ErrNotFound.
func (s *Store) ConfirmTOTP(ctx context.Context, admin string, step int64, codes []string) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		res, err := tx.ExecContext(ctx, `UPDATE admin_totp SET enabled = 1, last_step = ? WHERE admin = ? AND enabled = 0`,
			step, admin)
		if err != nil {
			return fmt.Errorf("panel store: confirm totp: %w", err)
		}
		if err := notFoundIfZero(res); err != nil {
			return err
		}
		return writeRecoveryCodes(ctx, tx, admin, codes)
	})
}

// UseTOTPStep records that admin's code for step was accepted, and reports
// false when that step or a later one was used already: the code is a
// replay. The comparison is in the statement, so two replicas cannot both
// accept one code.
func (s *Store) UseTOTPStep(ctx context.Context, admin string, step int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE admin_totp SET last_step = ? WHERE admin = ? AND enabled = 1 AND last_step < ?`,
		step, admin, step)
	if err != nil {
		return false, fmt.Errorf("panel store: use totp step: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("panel store: use totp step: %w", err)
	}
	return n == 1, nil
}

// DisableTOTP removes admin's secret and recovery codes.
func (s *Store) DisableTOTP(ctx context.Context, admin string) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		for _, q := range []string{`DELETE FROM admin_totp WHERE admin = ?`, `DELETE FROM admin_recovery_codes WHERE admin = ?`} {
			if _, err := tx.ExecContext(ctx, q, admin); err != nil {
				return fmt.Errorf("panel store: disable totp: %w", err)
			}
		}
		return nil
	})
}

// ReplaceRecoveryCodes makes codes admin's only recovery codes.
func (s *Store) ReplaceRecoveryCodes(ctx context.Context, admin string, codes []string) error {
	return s.inTx(ctx, func(tx *sqlTx) error { return writeRecoveryCodes(ctx, tx, admin, codes) })
}

func writeRecoveryCodes(ctx context.Context, tx *sqlTx, admin string, codes []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM admin_recovery_codes WHERE admin = ?`, admin); err != nil {
		return fmt.Errorf("panel store: drop recovery codes: %w", err)
	}
	for _, c := range codes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO admin_recovery_codes(admin, code_hash) VALUES (?, ?)`,
			admin, hashSecret(c)); err != nil {
			return fmt.Errorf("panel store: add recovery code: %w", err)
		}
	}
	return nil
}

// UseRecoveryCode spends one of admin's unused recovery codes, and reports
// false when code is not one of them.
func (s *Store) UseRecoveryCode(ctx context.Context, admin, code string, now time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE admin_recovery_codes SET used_at = ? WHERE admin = ? AND code_hash = ? AND used_at IS NULL`,
		now.Unix(), admin, hashSecret(code))
	if err != nil {
		return false, fmt.Errorf("panel store: use recovery code: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("panel store: use recovery code: %w", err)
	}
	return n == 1, nil
}

// RecoveryCodesLeft counts admin's unused recovery codes.
func (s *Store) RecoveryCodesLeft(ctx context.Context, admin string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_recovery_codes WHERE admin = ? AND used_at IS NULL`, admin).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("panel store: count recovery codes: %w", err)
	}
	return n, nil
}
