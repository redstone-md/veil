package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// MinPasswordLength is the shortest admin password the panel accepts.
const MinPasswordLength = 8

// Admin is a panel login. Its password hash never leaves the store. An
// admin holds a panel-wide Role, or, with Role "", the workspace roles in
// Grants (loaded by GetAdmin, ListAdmins and UpdateAdmin).
type Admin struct {
	Username  string
	Role      authz.Role
	Grants    []WorkspaceGrant
	Disabled  bool
	CreatedAt time.Time
	LastLogin *time.Time
}

// HasAdmin reports whether at least one admin login exists.
func (s *Store) HasAdmin(ctx context.Context) (bool, error) {
	var ok bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM admins)`).Scan(&ok); err != nil {
		return false, fmt.Errorf("panel store: count admins: %w", err)
	}
	return ok, nil
}

// CreateAdmin adds an admin login with a panel-wide role, or with role ""
// and workspace roles in grants (ErrBadGrant otherwise). An existing
// username is ErrDuplicateName, an unknown workspace ErrUnknownWorkspace.
func (s *Store) CreateAdmin(ctx context.Context, username, password string, role authz.Role, grants ...WorkspaceGrant) error {
	a := Admin{Role: role, Grants: grants}
	if err := checkAccess(&a); err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sqlTx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO admins(username, password_hash, created_at, role) VALUES (?, ?, ?, ?)`,
			username, hash, time.Now().Unix(), string(role))
		if err != nil {
			if tx.d.isUnique(err, "admins.username") {
				return fmt.Errorf("%w: %s", ErrDuplicateName, username)
			}
			return fmt.Errorf("panel store: insert admin: %w", err)
		}
		return writeGrants(ctx, tx, username, a.Grants)
	})
}

// SetAdminPassword replaces an existing admin's password.
func (s *Store) SetAdminPassword(ctx context.Context, username, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE admins SET password_hash = ? WHERE username = ?`, hash, username)
	if err != nil {
		return fmt.Errorf("panel store: set admin password: %w", err)
	}
	return notFoundIfZero(res)
}

// VerifyAdmin returns the admin when the username and password match and
// the login is enabled. An unknown user, a wrong password and a disabled
// login all yield ErrBadCredentials, so a sign-in reveals none of them.
func (s *Store) VerifyAdmin(ctx context.Context, username, password string) (Admin, error) {
	var hash []byte
	row := s.db.QueryRowContext(ctx, `SELECT `+adminCols+`, password_hash FROM admins WHERE username = ?`, username)
	a, err := scanAdmin(row, &hash)
	if errors.Is(err, ErrNotFound) {
		// Spend the same bcrypt time so response timing does not reveal
		// which usernames exist.
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return Admin{}, ErrBadCredentials
	}
	if err != nil {
		return Admin{}, err
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || a.Disabled {
		return Admin{}, ErrBadCredentials
	}
	return a, nil
}

// RecordAdminLogin stamps the admin's last sign-in at now.
func (s *Store) RecordAdminLogin(ctx context.Context, username string, now time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE admins SET last_login = ? WHERE username = ?`, now.Unix(), username); err != nil {
		return fmt.Errorf("panel store: record admin login: %w", err)
	}
	return nil
}

const adminCols = `username, role, disabled, created_at, last_login`

// scanAdmin reads adminCols, then any extra columns into extra. No row is
// ErrNotFound.
func scanAdmin(r rowScanner, extra ...any) (Admin, error) {
	var (
		a       Admin
		role    string
		created int64
		last    sql.NullInt64
	)
	err := r.Scan(append([]any{&a.Username, &role, &a.Disabled, &created, &last}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return Admin{}, ErrNotFound
	}
	if err != nil {
		return Admin{}, fmt.Errorf("panel store: scan admin: %w", err)
	}
	a.Role, a.CreatedAt, a.LastLogin = authz.Role(role), time.Unix(created, 0), timeOrNil(last)
	return a, nil
}

var dummyHash = sync.OnceValue(func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("veil"), bcrypt.DefaultCost)
	return h
})

func hashPassword(password string) ([]byte, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("panel store: bcrypt: %w", err)
	}
	return hash, nil
}
