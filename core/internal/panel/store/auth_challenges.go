package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Challenge is one short-lived step of a sign-in that spans requests: the
// password-passed step waiting for a second factor, a WebAuthn ceremony
// or an OIDC redirect. The client holds a random token; the store keeps
// its SHA-256, so every panel replica sharing the database can finish a
// step another began.
type Challenge struct {
	Kind  string
	Admin string // "" when the step does not know the admin yet
	Data  []byte // what the step needs to finish, as the caller encoded it
	// Attempts counts the tries TryChallenge allowed so far.
	Attempts int
}

// NewChallenge stores c until expires and returns its token. Expired
// challenges are dropped on the way, so the table cannot grow forever.
func (s *Store) NewChallenge(ctx context.Context, c Challenge, now, expires time.Time) (string, error) {
	token, hash, err := newSecret()
	if err != nil {
		return "", err
	}
	err = s.inTx(ctx, func(tx *sqlTx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM auth_challenges WHERE expires_at <= ?`, now.Unix()); err != nil {
			return fmt.Errorf("panel store: drop expired challenges: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO auth_challenges(token_hash, kind, admin, data, expires_at) VALUES (?, ?, ?, ?, ?)`,
			hash, c.Kind, c.Admin, string(c.Data), expires.Unix()); err != nil {
			return fmt.Errorf("panel store: new challenge: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// PeekChallenge returns the live challenge of kind token names without
// using it up; anything else is ErrNotFound.
func (s *Store) PeekChallenge(ctx context.Context, token, kind string, now time.Time) (Challenge, error) {
	return scanChallenge(s.db.QueryRowContext(ctx, `
SELECT kind, admin, data, attempts FROM auth_challenges WHERE token_hash = ? AND kind = ? AND expires_at > ?`,
		hashSecret(token), kind, now.Unix()))
}

// TakeChallenge returns the live challenge of kind token names and deletes
// it, so a step finishes at most once; anything else is ErrNotFound.
func (s *Store) TakeChallenge(ctx context.Context, token, kind string, now time.Time) (Challenge, error) {
	return scanChallenge(s.db.QueryRowContext(ctx, `
DELETE FROM auth_challenges WHERE token_hash = ? AND kind = ? AND expires_at > ?
RETURNING kind, admin, data, attempts`, hashSecret(token), kind, now.Unix()))
}

// TryChallenge counts one more try at the live challenge of kind token
// names and returns it, or ErrNotFound when there is none or it has had
// maxTries already. The count is one statement, so replicas answering
// at once cannot pass the limit together.
func (s *Store) TryChallenge(ctx context.Context, token, kind string, maxTries int, now time.Time) (Challenge, error) {
	return scanChallenge(s.db.QueryRowContext(ctx, `
UPDATE auth_challenges SET attempts = attempts + 1
WHERE token_hash = ? AND kind = ? AND expires_at > ? AND attempts < ?
RETURNING kind, admin, data, attempts`, hashSecret(token), kind, now.Unix(), maxTries))
}

// DeleteChallenge drops the challenge token names, if any.
func (s *Store) DeleteChallenge(ctx context.Context, token string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM auth_challenges WHERE token_hash = ?`, hashSecret(token)); err != nil {
		return fmt.Errorf("panel store: delete challenge: %w", err)
	}
	return nil
}

func scanChallenge(row rowScanner) (Challenge, error) {
	var (
		c    Challenge
		data string
	)
	err := row.Scan(&c.Kind, &c.Admin, &data, &c.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return Challenge{}, ErrNotFound
	}
	if err != nil {
		return Challenge{}, fmt.Errorf("panel store: read challenge: %w", err)
	}
	c.Data = []byte(data)
	return c, nil
}
