package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// MaxPasskeys is how many passkeys one admin may register.
const MaxPasskeys = 20

// ErrTooManyPasskeys refuses a passkey past MaxPasskeys.
var ErrTooManyPasskeys = errors.New("panel store: too many passkeys")

// Passkey is a WebAuthn credential an admin registered. Credential is the
// verified credential record (public key, signature counter, flags) as
// the WebAuthn library encodes it; the store does not read it.
type Passkey struct {
	ID           string
	Admin        string
	CredentialID []byte
	Name         string
	Credential   []byte
	CreatedAt    time.Time
	LastUsed     *time.Time
}

// WebAuthnHandle returns admin's WebAuthn user handle, making a random one
// on first use. It is what a discoverable passkey names its admin by, so
// it carries no username.
func (s *Store) WebAuthnHandle(ctx context.Context, admin string) ([]byte, error) {
	var fresh [32]byte
	if _, err := rand.Read(fresh[:]); err != nil {
		return nil, fmt.Errorf("panel store: generate webauthn handle: %w", err)
	}
	var handle []byte
	err := s.inTx(ctx, func(tx *sqlTx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE admins SET webauthn_handle = ? WHERE username = ? AND webauthn_handle IS NULL`,
			fresh[:], admin); err != nil {
			return fmt.Errorf("panel store: set webauthn handle: %w", err)
		}
		err := tx.QueryRowContext(ctx, `SELECT webauthn_handle FROM admins WHERE username = ?`, admin).Scan(&handle)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return handle, err
}

// AdminByWebAuthnHandle returns the admin a user handle names, or
// ErrNotFound.
func (s *Store) AdminByWebAuthnHandle(ctx context.Context, handle []byte) (Admin, error) {
	if len(handle) == 0 {
		return Admin{}, ErrNotFound
	}
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT username FROM admins WHERE webauthn_handle = ?`, handle).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return Admin{}, ErrNotFound
	}
	if err != nil {
		return Admin{}, fmt.Errorf("panel store: find webauthn handle: %w", err)
	}
	return s.GetAdmin(ctx, name)
}

// AddPasskey stores p under a fresh ID and returns it. A credential ID
// already registered is ErrDuplicateKey; past MaxPasskeys,
// ErrTooManyPasskeys.
func (s *Store) AddPasskey(ctx context.Context, p Passkey, now time.Time) (Passkey, error) {
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return Passkey{}, fmt.Errorf("panel store: generate passkey id: %w", err)
	}
	p.ID, p.CreatedAt, p.LastUsed = hex.EncodeToString(id[:]), time.Unix(now.Unix(), 0), nil
	err := s.inTx(ctx, func(tx *sqlTx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_passkeys WHERE admin = ?`, p.Admin).Scan(&n); err != nil {
			return fmt.Errorf("panel store: count passkeys: %w", err)
		}
		if n >= MaxPasskeys {
			return ErrTooManyPasskeys
		}
		_, err := tx.ExecContext(ctx, `
INSERT INTO admin_passkeys(id, admin, credential_id, name, credential, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			p.ID, p.Admin, p.CredentialID, p.Name, string(p.Credential), now.Unix())
		if tx.d.isUnique(err, "admin_passkeys.credential_id") {
			return ErrDuplicateKey
		}
		if err != nil {
			return fmt.Errorf("panel store: add passkey: %w", err)
		}
		return nil
	})
	return p, err
}

// Passkeys returns admin's passkeys, oldest first.
func (s *Store) Passkeys(ctx context.Context, admin string) ([]Passkey, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, admin, credential_id, name, credential, created_at, last_used FROM admin_passkeys
WHERE admin = ? ORDER BY created_at, id`, admin)
	if err != nil {
		return nil, fmt.Errorf("panel store: list passkeys: %w", err)
	}
	defer rows.Close()
	var out []Passkey
	for rows.Next() {
		var (
			p       Passkey
			cred    string
			created int64
			last    sql.NullInt64
		)
		if err := rows.Scan(&p.ID, &p.Admin, &p.CredentialID, &p.Name, &cred, &created, &last); err != nil {
			return nil, fmt.Errorf("panel store: list passkeys: %w", err)
		}
		p.Credential, p.CreatedAt, p.LastUsed = []byte(cred), time.Unix(created, 0), timeOrNil(last)
		out = append(out, p)
	}
	return out, rows.Err()
}

// UsePasskey saves the credential record a sign-in with the passkey
// credentialID updated (its signature counter) and stamps its last use.
func (s *Store) UsePasskey(ctx context.Context, admin string, credentialID, credential []byte, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `
UPDATE admin_passkeys SET credential = ?, last_used = ? WHERE admin = ? AND credential_id = ?`,
		string(credential), now.Unix(), admin, credentialID)
	if err != nil {
		return fmt.Errorf("panel store: use passkey: %w", err)
	}
	return notFoundIfZero(res)
}

// DeletePasskey removes admin's passkey id within guard, or answers
// ErrNotFound.
func (s *Store) DeletePasskey(ctx context.Context, admin, id string, guard PasswordlessGuard) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM admin_passkeys WHERE admin = ? AND id = ?`, admin, id)
		if err != nil {
			return fmt.Errorf("panel store: delete passkey: %w", err)
		}
		if err := notFoundIfZero(res); err != nil {
			return err
		}
		return guard.check(ctx, tx)
	})
}
