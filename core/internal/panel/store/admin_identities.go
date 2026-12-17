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

// ErrIdentityLinked refuses to link an identity-provider account that is
// linked to another admin already.
var ErrIdentityLinked = errors.New("panel store: identity is linked to another admin")

// Identity links an account at an OpenID Connect provider (issuer and
// subject, which the provider never reuses) to an admin.
type Identity struct {
	ID        string
	Admin     string
	Issuer    string
	Subject   string
	Email     string
	CreatedAt time.Time
	LastLogin *time.Time
}

// LinkIdentity links id's issuer and subject to id.Admin. Linking it to
// the same admin again only refreshes the email; to another admin it is
// ErrIdentityLinked.
func (s *Store) LinkIdentity(ctx context.Context, id Identity, now time.Time) error {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Errorf("panel store: generate identity id: %w", err)
	}
	return s.inTx(ctx, func(tx *sqlTx) error {
		var owner string
		err := tx.QueryRowContext(ctx, `SELECT admin FROM admin_identities WHERE issuer = ? AND subject = ?`,
			id.Issuer, id.Subject).Scan(&owner)
		switch {
		case err == nil && owner != id.Admin:
			return ErrIdentityLinked
		case err == nil:
			_, err = tx.ExecContext(ctx, `UPDATE admin_identities SET email = ? WHERE issuer = ? AND subject = ?`,
				id.Email, id.Issuer, id.Subject)
		case errors.Is(err, sql.ErrNoRows):
			_, err = tx.ExecContext(ctx, `
INSERT INTO admin_identities(id, admin, issuer, subject, email, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				hex.EncodeToString(raw[:]), id.Admin, id.Issuer, id.Subject, id.Email, now.Unix())
		}
		if err != nil {
			return fmt.Errorf("panel store: link identity: %w", err)
		}
		return nil
	})
}

// AdminByIdentity returns the admin linked to issuer and subject, stamping
// the identity's last sign-in, or ErrNotFound.
func (s *Store) AdminByIdentity(ctx context.Context, issuer, subject string, now time.Time) (Admin, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `
UPDATE admin_identities SET last_login = ? WHERE issuer = ? AND subject = ? RETURNING admin`,
		now.Unix(), issuer, subject).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return Admin{}, ErrNotFound
	}
	if err != nil {
		return Admin{}, fmt.Errorf("panel store: find identity: %w", err)
	}
	return s.GetAdmin(ctx, name)
}

// Identities returns the identities linked to admin, oldest first.
func (s *Store) Identities(ctx context.Context, admin string) ([]Identity, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, admin, issuer, subject, email, created_at, last_login FROM admin_identities
WHERE admin = ? ORDER BY created_at, id`, admin)
	if err != nil {
		return nil, fmt.Errorf("panel store: list identities: %w", err)
	}
	defer rows.Close()
	var out []Identity
	for rows.Next() {
		var (
			i       Identity
			created int64
			last    sql.NullInt64
		)
		if err := rows.Scan(&i.ID, &i.Admin, &i.Issuer, &i.Subject, &i.Email, &created, &last); err != nil {
			return nil, fmt.Errorf("panel store: list identities: %w", err)
		}
		i.CreatedAt, i.LastLogin = time.Unix(created, 0), timeOrNil(last)
		out = append(out, i)
	}
	return out, rows.Err()
}

// UnlinkIdentity removes admin's identity id within guard, or answers
// ErrNotFound.
func (s *Store) UnlinkIdentity(ctx context.Context, admin, id string, guard PasswordlessGuard) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM admin_identities WHERE admin = ? AND id = ?`, admin, id)
		if err != nil {
			return fmt.Errorf("panel store: unlink identity: %w", err)
		}
		if err := notFoundIfZero(res); err != nil {
			return err
		}
		return guard.check(ctx, tx)
	})
}
