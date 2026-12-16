package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/users"
)

// User is one panel user.
type User struct {
	ID, Name, PubkeyB64 string
	PrivkeySealed       []byte
	CreatedAt           time.Time
	ExpiresAt           *time.Time
	Quota               *int64
	Used                int64 // current month, all nodes
	LastSeen            *time.Time
	Status              users.Status
	Revision            int64
	DeviceLimit         *int     // nil = panel default, 0 = unlimited
	Groups              []string // group IDs; written by CreateUser and UpdateUser
}

// --- users ---

const selectUserSQL = `SELECT id, name, pubkey_b64, privkey_sealed, created_at, expires_at,
    quota, used, last_seen, status, revision, device_limit FROM users`

// CreateUser inserts u, assigning its ID, creation time and revision. An
// empty Status becomes active, and a user without Groups joins the default
// group. An unknown group is ErrNotFound.
func (s *Store) CreateUser(ctx context.Context, u User) (User, error) {
	id, err := users.NewID()
	if err != nil {
		return User{}, err
	}
	u.ID = id
	u.CreatedAt = time.Now()
	if u.Status == "" {
		u.Status = users.StatusActive
	}
	if err := checkLimit(u.DeviceLimit); err != nil {
		return User{}, err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if u.Revision, err = nextRevision(ctx, tx); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
INSERT INTO users (id, name, pubkey_b64, privkey_sealed, created_at, expires_at, quota, used, last_seen, status, revision, device_limit)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			u.ID, u.Name, u.PubkeyB64, u.PrivkeySealed, u.CreatedAt.Unix(), unixOrNull(u.ExpiresAt),
			u.Quota, u.Used, unixOrNull(u.LastSeen), string(u.Status), u.Revision, u.DeviceLimit)
		if err := classifyUserErr(err, u); err != nil {
			return err
		}
		if len(u.Groups) == 0 {
			d, err := getDefaults(ctx, tx)
			if err != nil {
				return err
			}
			u.Groups = []string{d.GroupID}
		}
		if err := insertUserGroups(ctx, tx, u.ID, u.Groups); err != nil {
			return err
		}
		u.Groups, err = userGroups(ctx, tx, u.ID)
		return err
	})
	if err != nil {
		return User{}, err
	}
	u.CreatedAt = time.Unix(u.CreatedAt.Unix(), 0)
	return u, nil
}

// UpdateUser applies fn to the stored user and writes the result back at a
// new revision. ID, CreatedAt and Revision cannot be changed by fn. The
// status written is settled at now (see SettleStatus), so fn states the
// operator's intent, active or revoked, and a quota or expiry change takes
// effect at once. Groups fn sets replace the user's, an unknown one being
// ErrNotFound. If fn returns an error nothing is written.
func (s *Store) UpdateUser(ctx context.Context, id string, now time.Time, fn func(*User) error) (User, error) {
	var out User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		u, err := scanUser(tx.QueryRowContext(ctx, selectUserSQL+` WHERE id = ?`, id))
		if err != nil {
			return err
		}
		if u.Groups, err = userGroups(ctx, tx, id); err != nil {
			return err
		}
		groups := slices.Clone(u.Groups)
		if err := fn(&u); err != nil {
			return err
		}
		if err := checkLimit(u.DeviceLimit); err != nil {
			return err
		}
		u.ID = id
		u.Status = SettleStatus(u, now)
		if u.Revision, err = nextRevision(ctx, tx); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
UPDATE users SET name = ?, pubkey_b64 = ?, privkey_sealed = ?, expires_at = ?, quota = ?,
    used = ?, last_seen = ?, status = ?, revision = ?, device_limit = ? WHERE id = ?`,
			u.Name, u.PubkeyB64, u.PrivkeySealed, unixOrNull(u.ExpiresAt), u.Quota,
			u.Used, unixOrNull(u.LastSeen), string(u.Status), u.Revision, u.DeviceLimit, id)
		if err := classifyUserErr(err, u); err != nil {
			return err
		}
		if !slices.Equal(u.Groups, groups) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM user_groups WHERE user_id = ?`, id); err != nil {
				return fmt.Errorf("panel store: clear user groups: %w", err)
			}
			if err := insertUserGroups(ctx, tx, id, u.Groups); err != nil {
				return err
			}
			if u.Groups, err = userGroups(ctx, tx, id); err != nil {
				return err
			}
		}
		out = u
		return nil
	})
	return out, err
}

// DeleteUser removes the user and records a tombstone at a new revision.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("panel store: delete user: %w", err)
		}
		if err := notFoundIfZero(res); err != nil {
			return err
		}
		rev, err := nextRevision(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO tombstones(id, revision) VALUES (?, ?)`, id, rev); err != nil {
			return fmt.Errorf("panel store: tombstone: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM node_usage WHERE user_id = ?`, id); err != nil {
			return fmt.Errorf("panel store: delete user usage: %w", err)
		}
		return nil
	})
}

// GetUser fetches a user by ID.
func (s *Store) GetUser(ctx context.Context, id string) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, selectUserSQL+` WHERE id = ?`, id))
	if err != nil {
		return User{}, err
	}
	if u.Groups, err = s.UserGroups(ctx, id); err != nil {
		return User{}, err
	}
	return u, nil
}

// ListUsers returns every user, oldest first.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	return queryUsers(ctx, s.db, selectUserSQL+` ORDER BY created_at, id`)
}

func scanUser(r rowScanner) (User, error) {
	var (
		u                        User
		created                  int64
		expires, quota, lastSeen sql.NullInt64
		limit                    sql.NullInt64
		status                   string
	)
	err := r.Scan(&u.ID, &u.Name, &u.PubkeyB64, &u.PrivkeySealed, &created, &expires,
		&quota, &u.Used, &lastSeen, &status, &u.Revision, &limit)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("panel store: scan user: %w", err)
	}
	u.CreatedAt = time.Unix(created, 0)
	u.ExpiresAt = timeOrNil(expires)
	u.LastSeen = timeOrNil(lastSeen)
	if quota.Valid {
		u.Quota = &quota.Int64
	}
	u.Status = users.Status(status)
	u.DeviceLimit = intOrNil(limit)
	return u, nil
}

// queryUsers runs a users query and loads each user's Groups.
func queryUsers(ctx context.Context, q execer, query string, args ...any) ([]User, error) {
	out, err := scanUsers(ctx, q, query, args...)
	if err != nil || len(out) == 0 {
		return out, err
	}
	groups, err := groupsByUser(ctx, q, "")
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Groups = groups[out[i].ID]
	}
	return out, nil
}

func scanUsers(ctx context.Context, q execer, query string, args ...any) ([]User, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("panel store: query users: %w", err)
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func classifyUserErr(err error, u User) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "users.name"):
		return fmt.Errorf("%w: %s", ErrDuplicateName, u.Name)
	case strings.Contains(msg, "users.pubkey_b64"):
		return fmt.Errorf("%w: %s", ErrDuplicateKey, u.PubkeyB64)
	default:
		return fmt.Errorf("panel store: write user: %w", err)
	}
}
