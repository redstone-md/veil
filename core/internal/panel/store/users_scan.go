package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/redstone-md/veil/core/internal/users"
)

func scanUser(r rowScanner) (User, error) {
	var (
		u                        User
		created                  int64
		expires, quota, lastSeen sql.NullInt64
		limit, periodEnd, onHold sql.NullInt64
		deviceCap                sql.NullInt64
		status, tags, strategy   string
		periodStart              int64
	)
	err := r.Scan(&u.ID, &u.Name, &u.PubkeyB64, &u.PrivkeySealed, &created, &expires,
		&quota, &u.Used, &lastSeen, &status, &u.Revision, &limit,
		&u.Note, &tags, &strategy, &periodStart, &periodEnd, &onHold, &u.Workspace, &deviceCap)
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
	u.deviceCap = intOrNil(deviceCap)
	u.ResetStrategy = ResetStrategy(strategy)
	u.PeriodStart = time.Unix(periodStart, 0)
	u.PeriodEnd = timeOrNil(periodEnd)
	u.OnHoldDays = intOrNil(onHold)
	if u.Tags, err = decodeTags(tags); err != nil {
		return User{}, err
	}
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

func classifyUserErr(d *dialect, err error, u User) error {
	if err == nil {
		return nil
	}
	switch {
	case d.isUnique(err, "users.name"):
		return fmt.Errorf("%w: %s", ErrDuplicateName, u.Name)
	case d.isUnique(err, "users.pubkey_b64"):
		return fmt.Errorf("%w: %s", ErrDuplicateKey, u.PubkeyB64)
	default:
		return fmt.Errorf("panel store: write user: %w", err)
	}
}

// sameLimit reports whether two device limits are the same setting.
func sameLimit(a, b *int) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
