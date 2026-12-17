package store

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// ErrLastOwner refuses a change that would leave the panel without an
// enabled owner, who alone can manage the other owners.
var ErrLastOwner = errors.New("panel store: the last owner cannot be removed, disabled or demoted")

// GetAdmin returns the admin called username with their workspace roles,
// or ErrNotFound.
func (s *Store) GetAdmin(ctx context.Context, username string) (Admin, error) {
	return getAdmin(ctx, s.db, username)
}

func getAdmin(ctx context.Context, q execer, username string) (Admin, error) {
	a, err := scanAdmin(q.QueryRowContext(ctx, `SELECT `+adminCols+` FROM admins WHERE username = ?`, username))
	if err != nil {
		return Admin{}, err
	}
	grants, err := grantsByAdmin(ctx, q, ` WHERE admin = ?`, username)
	a.Grants = grants[username]
	return a, err
}

// ListAdmins returns every admin with their workspace roles, oldest
// first.
func (s *Store) ListAdmins(ctx context.Context) ([]Admin, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+adminCols+` FROM admins ORDER BY created_at, username`)
	if err != nil {
		return nil, fmt.Errorf("panel store: list admins: %w", err)
	}
	defer rows.Close()
	var out []Admin
	for rows.Next() {
		a, err := scanAdmin(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("panel store: list admins: %w", err)
	}
	grants, err := grantsByAdmin(ctx, s.db, "")
	for i := range out {
		out[i].Grants = grants[out[i].Username]
	}
	return out, err
}

// UpdateAdmin applies fn to the admin's role, workspace roles and disabled
// flag and saves them. A change that leaves no enabled owner is
// ErrLastOwner and is not saved, nor is one that leaves no owner who can
// sign in under guard (ErrNoOwnerSignIn), nor one that breaks checkAccess
// (ErrBadGrant); an unknown admin is ErrNotFound, an unknown workspace
// ErrUnknownWorkspace.
func (s *Store) UpdateAdmin(ctx context.Context, username string, guard PasswordlessGuard, fn func(*Admin)) (Admin, error) {
	var a Admin
	err := s.inTx(ctx, func(tx *sqlTx) error {
		var err error
		if a, err = getAdmin(ctx, tx, username); err != nil {
			return err
		}
		wasOwner, grants := isActiveOwner(a), slices.Clone(a.Grants)
		fn(&a)
		a.Username = username
		if err := checkAccess(&a); err != nil {
			return err
		}
		if !slices.Equal(grants, a.Grants) {
			if err := writeGrants(ctx, tx, username, a.Grants); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE admins SET role = ?, disabled = ? WHERE username = ?`,
			string(a.Role), a.Disabled, username); err != nil {
			return fmt.Errorf("panel store: update admin: %w", err)
		}
		if wasOwner && !isActiveOwner(a) {
			return ownerLeft(ctx, tx, guard)
		}
		return nil
	})
	return a, err
}

// DeleteAdmin removes the admin and, with it, the API tokens they made.
// Removing the last enabled owner is ErrLastOwner, removing the last owner
// who can sign in under guard ErrNoOwnerSignIn.
func (s *Store) DeleteAdmin(ctx context.Context, username string, guard PasswordlessGuard) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		a, err := scanAdmin(tx.QueryRowContext(ctx, `SELECT `+adminCols+` FROM admins WHERE username = ?`, username))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM admins WHERE username = ?`, username); err != nil {
			return fmt.Errorf("panel store: delete admin: %w", err)
		}
		if isActiveOwner(a) {
			return ownerLeft(ctx, tx, guard)
		}
		return nil
	})
}

// ownerLeft checks what an owner's removal, demotion or disabling must
// keep: an enabled owner, and, while password sign-in is off, one who can
// sign in without a password; otherwise everyone would be locked out but
// for the break-glass command.
func ownerLeft(ctx context.Context, tx *sqlTx, guard PasswordlessGuard) error {
	if err := ensureOwnerLeft(ctx, tx); err != nil {
		return err
	}
	return guard.check(ctx, tx)
}

func isActiveOwner(a Admin) bool { return a.Role == authz.RoleOwner && !a.Disabled }

// ensureOwnerLeft returns ErrLastOwner when no enabled owner remains, which
// rolls back the transaction it runs in.
func ensureOwnerLeft(ctx context.Context, tx *sqlTx) error {
	var ok bool
	err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM admins WHERE role = ? AND disabled = 0)`, string(authz.RoleOwner)).Scan(&ok)
	if err != nil {
		return fmt.Errorf("panel store: count owners: %w", err)
	}
	if !ok {
		return ErrLastOwner
	}
	return nil
}
