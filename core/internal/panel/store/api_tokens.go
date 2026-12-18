package store

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// APITokenPrefix starts every API token, so a leaked one is easy to spot in
// logs and by secret scanners.
const APITokenPrefix = "vpt_"

// touchEvery bounds how often a token's last use is written: at most once a
// minute per token, whatever address it comes from (ADR-0006).
const touchEvery = time.Minute

// APIToken is an issued API token. Only its secret's hash is stored, so the
// token cannot be shown again. A token stands either for a Role, whose
// permissions it holds as they are when it is used, or for a fixed list
// of Scopes; the other is empty.
type APIToken struct {
	ID         string
	Name       string
	Role       authz.Role
	Scopes     []authz.Permission
	CreatedBy  string
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
	LastUsedIP string
}

// CreateAPIToken stores t under a fresh ID and secret and returns it with
// the full token, "vpt_<id>_<secret>", which is shown once. t.CreatedBy
// must name an admin.
func (s *Store) CreateAPIToken(ctx context.Context, t APIToken, now time.Time) (APIToken, string, error) {
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return APIToken{}, "", fmt.Errorf("panel store: generate token id: %w", err)
	}
	secret, hash, err := newSecret()
	if err != nil {
		return APIToken{}, "", err
	}
	scopes, err := json.Marshal(t.Scopes)
	if err != nil {
		return APIToken{}, "", fmt.Errorf("panel store: encode scopes: %w", err)
	}
	t.ID, t.CreatedAt = hex.EncodeToString(id[:]), time.Unix(now.Unix(), 0)
	_, err = s.db.ExecContext(ctx, `
INSERT INTO api_tokens(id, secret_hash, name, role, scopes, created_by, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, t.ID, hash, t.Name, string(t.Role), string(scopes), t.CreatedBy, now.Unix(), unixOrNull(t.ExpiresAt))
	if err != nil {
		return APIToken{}, "", fmt.Errorf("panel store: create api token: %w", err)
	}
	return t, APITokenPrefix + t.ID + "_" + secret, nil
}

const apiTokenCols = `id, name, role, scopes, created_by, created_at, expires_at, last_used_at, last_used_ip`

// ListAPITokens returns every token, newest first.
func (s *Store) ListAPITokens(ctx context.Context) ([]APIToken, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+apiTokenCols+` FROM api_tokens ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("panel store: list api tokens: %w", err)
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		t, err := scanAPIToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteAPIToken revokes a token; an unknown ID is ErrNotFound.
func (s *Store) DeleteAPIToken(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("panel store: delete api token: %w", err)
	}
	return notFoundIfZero(res)
}

// AuthAPIToken returns the token and the admin who made it when token is a
// live API token: well formed, matching, not expired at now, and made by an
// enabled admin. Anything else is ErrBadCredentials.
func (s *Store) AuthAPIToken(ctx context.Context, token string, now time.Time) (APIToken, Admin, error) {
	id, secret, ok := strings.Cut(strings.TrimPrefix(token, APITokenPrefix), "_")
	if !ok || !strings.HasPrefix(token, APITokenPrefix) {
		return APIToken{}, Admin{}, ErrBadCredentials
	}
	var hash []byte
	t, err := scanAPIToken(s.db.QueryRowContext(ctx,
		`SELECT `+apiTokenCols+`, secret_hash FROM api_tokens WHERE id = ?`, id), &hash)
	if errors.Is(err, ErrNotFound) {
		return APIToken{}, Admin{}, ErrBadCredentials
	}
	if err != nil {
		return APIToken{}, Admin{}, err
	}
	if subtle.ConstantTimeCompare(hash, hashSecret(secret)) != 1 || (t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)) {
		return APIToken{}, Admin{}, ErrBadCredentials
	}
	a, err := s.GetAdmin(ctx, t.CreatedBy)
	if errors.Is(err, ErrNotFound) || (err == nil && a.Disabled) {
		return APIToken{}, Admin{}, ErrBadCredentials
	}
	return t, a, err
}

// TouchAPIToken records a use of the token from ip at now. It writes at most
// once per touchEvery, so the last use shown may be up to that old.
func (s *Store) TouchAPIToken(ctx context.Context, id, ip string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE api_tokens SET last_used_at = ?, last_used_ip = ?
WHERE id = ? AND (last_used_at IS NULL OR last_used_at <= ?)`,
		now.Unix(), ip, id, now.Add(-touchEvery).Unix())
	if err != nil {
		return fmt.Errorf("panel store: touch api token: %w", err)
	}
	return nil
}

// scanAPIToken reads apiTokenCols, then any extra columns into extra. No row
// is ErrNotFound.
func scanAPIToken(r rowScanner, extra ...any) (APIToken, error) {
	var (
		t                 APIToken
		role, scopes      string
		created           int64
		expires, lastUsed sql.NullInt64
	)
	err := r.Scan(append([]any{&t.ID, &t.Name, &role, &scopes, &t.CreatedBy, &created, &expires, &lastUsed, &t.LastUsedIP}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return APIToken{}, ErrNotFound
	}
	if err != nil {
		return APIToken{}, fmt.Errorf("panel store: scan api token: %w", err)
	}
	if err := json.Unmarshal([]byte(scopes), &t.Scopes); err != nil {
		return APIToken{}, fmt.Errorf("panel store: decode scopes: %w", err)
	}
	t.Role = authz.Role(role)
	t.CreatedAt, t.ExpiresAt, t.LastUsedAt = time.Unix(created, 0), timeOrNil(expires), timeOrNil(lastUsed)
	return t, nil
}
