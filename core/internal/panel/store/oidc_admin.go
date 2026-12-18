package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// CreateLinkedAdmin adds an admin as CreateAdmin does and links the
// identity-provider account id to them in the same transaction, for an
// admin made on their first OIDC sign-in: if the link fails, no admin is
// left behind whose name would stay taken. id.Admin is set to username.
// An identity linked to another admin already is ErrIdentityLinked.
func (s *Store) CreateLinkedAdmin(ctx context.Context, username, password string, role authz.Role,
	grants []WorkspaceGrant, id Identity, now time.Time) error {
	a := Admin{Username: username, Role: role, Grants: grants}
	if err := checkAccess(&a); err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	rowID, err := newIdentityID()
	if err != nil {
		return err
	}
	id.Admin = username
	return s.inTx(ctx, func(tx *sqlTx) error {
		if err := insertAdmin(ctx, tx, a, hash, now); err != nil {
			return err
		}
		return linkIdentity(ctx, tx, rowID, id, now)
	})
}

// insertAdmin adds a's login with its password hash and workspace roles.
// A taken username is ErrDuplicateName, an unknown workspace
// ErrUnknownWorkspace.
func insertAdmin(ctx context.Context, tx *sqlTx, a Admin, hash []byte, now time.Time) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO admins(username, password_hash, created_at, role) VALUES (?, ?, ?, ?)`,
		a.Username, hash, now.Unix(), string(a.Role))
	if err != nil {
		if tx.d.isUnique(err, "admins.username") {
			return fmt.Errorf("%w: %s", ErrDuplicateName, a.Username)
		}
		return fmt.Errorf("panel store: insert admin: %w", err)
	}
	return writeGrants(ctx, tx, a.Username, a.Grants)
}

// newIdentityID is the row ID of a new identity link.
func newIdentityID() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("panel store: generate identity id: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

// linkIdentity links id's issuer and subject to id.Admin under row ID
// rowID. Linking it to the same admin again only refreshes the email; to
// another admin it is ErrIdentityLinked.
func linkIdentity(ctx context.Context, tx *sqlTx, rowID string, id Identity, now time.Time) error {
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
			rowID, id.Admin, id.Issuer, id.Subject, id.Email, now.Unix())
	}
	if err != nil {
		return fmt.Errorf("panel store: link identity: %w", err)
	}
	return nil
}
