package store

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/redstone-md/veil/core/internal/users"
)

// JoinToken is an issued join token. Only its hash is stored, so the secret
// cannot be shown again; re-issuing is the way to a new command.
type JoinToken struct {
	ID, Name  string
	GroupID   string // the group the node joins
	CreatedAt time.Time
	ExpiresAt time.Time
}

// CreateJoinToken issues a single-use token for a node called name, which
// joins group groupID. The returned secret is shown once; only its hash is
// stored. An unknown group is ErrNotFound.
func (s *Store) CreateJoinToken(ctx context.Context, name, groupID string, ttl time.Duration, now time.Time) (secret string, err error) {
	id, err := users.NewID()
	if err != nil {
		return "", err
	}
	secret, hash, err := newSecret()
	if err != nil {
		return "", err
	}
	err = s.inTx(ctx, func(tx *sqlTx) error {
		if err := requireGroup(ctx, tx, groupID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
INSERT INTO join_tokens(id, secret_hash, name, created_at, expires_at, group_id) VALUES (?, ?, ?, ?, ?, ?)`,
			joinTokenPrefix+id, hash, name, now.Unix(), now.Add(ttl).Unix(), groupID)
		if err != nil {
			return fmt.Errorf("panel store: create join token: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return secret, nil
}

// pendingSQL matches join tokens that no node has redeemed and that have not
// expired at the bound time, with the expiry rule RedeemJoinToken applies.
const pendingSQL = `used_at IS NULL AND expires_at >= ?`

// PendingJoinTokens returns the tokens still waiting for a node at now,
// oldest first.
func (s *Store) PendingJoinTokens(ctx context.Context, now time.Time) ([]JoinToken, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, COALESCE(group_id, ''), created_at, expires_at FROM join_tokens WHERE `+pendingSQL+` ORDER BY created_at, id`,
		now.Unix())
	if err != nil {
		return nil, fmt.Errorf("panel store: list join tokens: %w", err)
	}
	defer rows.Close()
	var out []JoinToken
	for rows.Next() {
		var (
			jt               JoinToken
			created, expires int64
		)
		if err := rows.Scan(&jt.ID, &jt.Name, &jt.GroupID, &created, &expires); err != nil {
			return nil, fmt.Errorf("panel store: scan join token: %w", err)
		}
		jt.CreatedAt, jt.ExpiresAt = time.Unix(created, 0), time.Unix(expires, 0)
		out = append(out, jt)
	}
	return out, rows.Err()
}

// ReissueJoinToken replaces the secret of a pending token with a fresh one
// valid for ttl from now, keeping its ID, name and group. The old secret stops
// working in the same write. A token that is unknown, redeemed or expired
// yields ErrNotFound.
func (s *Store) ReissueJoinToken(ctx context.Context, id string, ttl time.Duration, now time.Time) (JoinToken, string, error) {
	secret, hash, err := newSecret()
	if err != nil {
		return JoinToken{}, "", err
	}
	jt := JoinToken{ID: id, CreatedAt: time.Unix(now.Unix(), 0), ExpiresAt: time.Unix(now.Add(ttl).Unix(), 0)}
	err = s.db.QueryRowContext(ctx,
		`UPDATE join_tokens SET secret_hash = ?, created_at = ?, expires_at = ?
		 WHERE id = ? AND `+pendingSQL+` RETURNING name, COALESCE(group_id, '')`,
		hash, jt.CreatedAt.Unix(), jt.ExpiresAt.Unix(), id, now.Unix(),
	).Scan(&jt.Name, &jt.GroupID)
	if errors.Is(err, sql.ErrNoRows) {
		return JoinToken{}, "", ErrNotFound
	}
	if err != nil {
		return JoinToken{}, "", fmt.Errorf("panel store: reissue join token: %w", err)
	}
	return jt, secret, nil
}

// DeleteJoinToken removes a token that no node has redeemed, so its secret
// stops working. A redeemed or unknown token yields ErrNotFound.
func (s *Store) DeleteJoinToken(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM join_tokens WHERE id = ? AND used_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("panel store: delete join token: %w", err)
	}
	return notFoundIfZero(res)
}

// RedeemJoinToken exchanges a join token's secret for a new node in the
// token's group and the node's secret, marking the token used. It fails with ErrNotFound, ErrTokenUsed or
// ErrTokenExpired and creates nothing in those cases.
func (s *Store) RedeemJoinToken(ctx context.Context, secret string, now time.Time) (Node, string, error) {
	var (
		node       Node
		nodeSecret string
	)
	err := s.inTx(ctx, func(tx *sqlTx) error {
		want := hashSecret(secret)
		var (
			hash    []byte
			name    string
			groupID string
			expires int64
			usedAt  sql.NullInt64
		)
		err := tx.QueryRowContext(ctx,
			`SELECT secret_hash, name, group_id, expires_at, used_at FROM join_tokens WHERE secret_hash = ?`, want,
		).Scan(&hash, &name, &groupID, &expires, &usedAt)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && subtle.ConstantTimeCompare(hash, want) != 1) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("panel store: lookup join token: %w", err)
		}
		if usedAt.Valid {
			return ErrTokenUsed
		}
		if now.Unix() > expires {
			return ErrTokenExpired
		}

		id, err := users.NewID()
		if err != nil {
			return err
		}
		var secretHash []byte
		if nodeSecret, secretHash, err = newSecret(); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO nodes(id, name, created_at, secret_hash) VALUES (?, ?, ?, ?)`,
			id, name, now.Unix(), secretHash); err != nil {
			return fmt.Errorf("panel store: create node: %w", err)
		}
		if err := insertNodeGroups(ctx, tx, id, []string{groupID}); err != nil {
			return err
		}
		// used_at IS NULL holds even if another replica redeemed the token
		// since the read: then nothing is marked and this redemption fails.
		res, err := tx.ExecContext(ctx,
			`UPDATE join_tokens SET used_at = ?, node_id = ? WHERE secret_hash = ? AND used_at IS NULL`,
			now.Unix(), id, want)
		if err != nil {
			return fmt.Errorf("panel store: mark join token used: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return fmt.Errorf("panel store: mark join token used: %w", err)
		} else if n == 0 {
			return ErrTokenUsed
		}
		node = Node{ID: id, Name: name, CreatedAt: time.Unix(now.Unix(), 0), GroupIDs: []string{groupID}}
		return nil
	})
	if err != nil {
		return Node{}, "", err
	}
	return node, nodeSecret, nil
}
