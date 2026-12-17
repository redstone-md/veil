package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// SessionStage is how far a session's sign-in went.
type SessionStage string

const (
	// StageFull is a session that may use the console as its role allows.
	StageFull SessionStage = ""
	// StageEnroll is a session that may only set up a second factor: the
	// panel requires one and the admin has none yet.
	StageEnroll SessionStage = "enroll"
)

// AdminSession is one signed-in admin. The role is fixed for the session's
// life: changing an admin's role, disabling or removing them ends their
// sessions. CreatedAt is the sign-in, for changes that need a recent one.
type AdminSession struct {
	Admin     string
	Role      authz.Role
	Stage     SessionStage
	CreatedAt time.Time
	ExpiresAt time.Time
}

// OpenSession starts a session for admin with role at stage, valid until
// expires, and returns its token. Only the token's hash is stored. Expired
// sessions are dropped on the way, so the table cannot grow forever.
func (s *Store) OpenSession(ctx context.Context, admin string, role authz.Role, stage SessionStage, now, expires time.Time) (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("panel store: generate session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(b[:])
	err := s.inTx(ctx, func(tx *sqlTx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM admin_sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
			return fmt.Errorf("panel store: drop expired sessions: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO admin_sessions(token_hash, admin, role, stage, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?)`, hashSecret(token), admin, string(role), string(stage), now.Unix(), expires.Unix()); err != nil {
			return fmt.Errorf("panel store: open session: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// Session returns the live session token names at now; an unknown or
// expired token is ErrNotFound.
func (s *Store) Session(ctx context.Context, token string, now time.Time) (AdminSession, error) {
	var (
		ss               AdminSession
		role, stage      string
		created, expires int64
	)
	err := s.db.QueryRowContext(ctx, `
SELECT admin, role, stage, created_at, expires_at FROM admin_sessions WHERE token_hash = ? AND expires_at > ?`,
		hashSecret(token), now.Unix()).Scan(&ss.Admin, &role, &stage, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return AdminSession{}, ErrNotFound
	}
	if err != nil {
		return AdminSession{}, fmt.Errorf("panel store: lookup session: %w", err)
	}
	ss.Role, ss.Stage = authz.Role(role), SessionStage(stage)
	ss.CreatedAt, ss.ExpiresAt = time.Unix(created, 0), time.Unix(expires, 0)
	return ss, nil
}

// CloseSession ends the session token names, if any.
func (s *Store) CloseSession(ctx context.Context, token string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, hashSecret(token)); err != nil {
		return fmt.Errorf("panel store: close session: %w", err)
	}
	return nil
}

// RevokeSessions ends every session of admin except the one keep names
// ("" keeps none).
func (s *Store) RevokeSessions(ctx context.Context, admin, keep string) error {
	query, args := `DELETE FROM admin_sessions WHERE admin = ?`, []any{admin}
	if keep != "" {
		query, args = query+` AND token_hash <> ?`, append(args, hashSecret(keep))
	}
	_, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("panel store: revoke sessions: %w", err)
	}
	return nil
}
