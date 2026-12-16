package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// HasAdmin reports whether at least one admin login exists.
func (s *Store) HasAdmin(ctx context.Context) (bool, error) {
	var ok bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM admins)`).Scan(&ok); err != nil {
		return false, fmt.Errorf("panel store: count admins: %w", err)
	}
	return ok, nil
}

// CreateAdmin adds an admin login. An existing username is ErrDuplicateName.
func (s *Store) CreateAdmin(ctx context.Context, username, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO admins(username, password_hash, created_at) VALUES (?, ?, ?)`,
		username, hash, time.Now().Unix())
	if err != nil {
		if strings.Contains(err.Error(), "admins.username") {
			return fmt.Errorf("%w: %s", ErrDuplicateName, username)
		}
		return fmt.Errorf("panel store: insert admin: %w", err)
	}
	return nil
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

// VerifyAdmin returns nil when the username and password match. An unknown
// user and a wrong password both yield ErrBadCredentials.
func (s *Store) VerifyAdmin(ctx context.Context, username, password string) error {
	var hash []byte
	err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM admins WHERE username = ?`, username).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		// Spend the same bcrypt time so response timing does not reveal
		// which usernames exist.
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return ErrBadCredentials
	}
	if err != nil {
		return fmt.Errorf("panel store: lookup admin: %w", err)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil {
		return ErrBadCredentials
	}
	return nil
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
