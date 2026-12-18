package store

import (
	"context"
	"database/sql"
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
	Used                int64 // current period, all nodes
	LastSeen            *time.Time
	Status              users.Status
	Revision            int64
	DeviceLimit         *int     // nil = panel default, 0 = unlimited
	Groups              []string // group IDs; written by CreateUser and UpdateUser

	Note          string
	Tags          []string
	ResetStrategy ResetStrategy // "" on CreateUser = the panel default
	PeriodStart   time.Time     // start of the current usage period
	PeriodEnd     *time.Time    // per-user reset time; nil for month and never
	OnHoldDays    *int          // set while on hold: the expiry that starts at first connection
	Workspace     string        // "" on CreateUser = DefaultWorkspace; never changes

	// deviceCap is the workspace's device cap as read with the user, nil
	// for none; EffectiveLimit holds the user to it.
	deviceCap *int
}

const selectUserSQL = `SELECT id, name, pubkey_b64, privkey_sealed, created_at, expires_at,
    quota, used, last_seen, status, revision, device_limit,
    note, tags, reset_strategy, period_start, period_end, on_hold_days, workspace_id,
    (SELECT max_device_limit FROM workspaces WHERE workspaces.id = users.workspace_id) FROM users`

// CreateUser inserts u, assigning its ID, creation time and revision. An
// empty Status becomes active, an empty ResetStrategy the panel default, and
// an empty Workspace DefaultWorkspace. The usage period starts at
// PeriodStart, or at creation when that is zero. A user with OnHoldDays is
// on hold unless revoked. The user must fit its workspace's quotas (see
// admitUser) and its groups must be the workspace's: a user without Groups
// joins the workspace's default group (see workspaceDefaultGroup). An
// unknown group is ErrNotFound, an unknown workspace ErrUnknownWorkspace;
// invalid metadata is one of the errors CheckMeta returns.
func (s *Store) CreateUser(ctx context.Context, u User) (User, error) {
	id, err := users.NewID()
	if err != nil {
		return User{}, err
	}
	u.ID = id
	u.CreatedAt = time.Unix(time.Now().Unix(), 0)
	if u.Status == "" {
		u.Status = users.StatusActive
	}
	if u.Workspace == "" {
		u.Workspace = DefaultWorkspace
	}
	asked := u
	err = s.inTx(ctx, func(tx *sqlTx) error {
		u = asked
		d, err := getDefaults(ctx, tx)
		if err != nil {
			return err
		}
		if u.ResetStrategy == "" {
			u.ResetStrategy = d.ResetStrategy
		}
		if err := admitUser(ctx, tx, &u, u.CreatedAt); err != nil {
			return err
		}
		if err := CheckMeta(&u); err != nil {
			return err
		}
		anchor := u.CreatedAt
		if !u.PeriodStart.IsZero() {
			anchor = u.PeriodStart
		}
		u.PeriodStart, u.PeriodEnd = u.ResetStrategy.period(anchor, anchor)
		if u.OnHoldDays != nil && u.Status != users.StatusRevoked {
			u.Status = StatusOnHold
		}
		if u.Revision, err = nextRevision(ctx, tx); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO users (id, name, pubkey_b64, privkey_sealed, created_at, expires_at, quota, used, last_seen, status, revision, device_limit,
                   note, tags, reset_strategy, period_start, period_end, on_hold_days, workspace_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			u.ID, u.Name, u.PubkeyB64, u.PrivkeySealed, u.CreatedAt.Unix(), unixOrNull(u.ExpiresAt),
			u.Quota, u.Used, unixOrNull(u.LastSeen), string(u.Status), u.Revision, u.DeviceLimit,
			u.Note, encodeTags(u.Tags), string(u.ResetStrategy), u.PeriodStart.Unix(), unixOrNull(u.PeriodEnd), u.OnHoldDays,
			u.Workspace)
		if err := classifyUserErr(tx.d, err, u); err != nil {
			return err
		}
		if len(u.Groups) == 0 {
			g, err := workspaceDefaultGroup(ctx, tx, u.Workspace, d.GroupID)
			if err != nil {
				return err
			}
			u.Groups = []string{g}
		}
		if err := insertUserGroups(ctx, tx, u.ID, u.Workspace, u.Groups); err != nil {
			return err
		}
		u.Groups, err = userGroups(ctx, tx, u.ID)
		return err
	})
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// UpdateUser applies fn to the stored user and writes the result back at a
// new revision. ID, CreatedAt and Revision cannot be changed by fn. The
// status written is settled at now (see SettleStatus), so fn states the
// operator's intent, active or revoked, and a quota or expiry change takes
// effect at once. Groups fn sets replace the user's, an unknown one being
// ErrNotFound, one of another workspace ErrGroupWorkspace. A new device
// limit must keep within the workspace's cap (ErrQuotaDevices). A new
// ResetStrategy starts a new usage period at now, without resetting Used.
// If fn returns an error, or the result fails CheckMeta, nothing is written.
// A user outside sc is ErrNotFound, as an unknown one is.
func (s *Store) UpdateUser(ctx context.Context, sc Scope, id string, now time.Time, fn func(*User) error) (User, error) {
	var out User
	err := s.inTx(ctx, func(tx *sqlTx) error {
		u, err := scanUser(queryUserIn(ctx, tx, sc, id))
		if err != nil {
			return err
		}
		if u.Groups, err = userGroups(ctx, tx, id); err != nil {
			return err
		}
		groups, strategy, workspace, limit := slices.Clone(u.Groups), u.ResetStrategy, u.Workspace, u.DeviceLimit
		if err := fn(&u); err != nil {
			return err
		}
		if err := CheckMeta(&u); err != nil {
			return err
		}
		u.Workspace = workspace
		if !sameLimit(limit, u.DeviceLimit) {
			if err := checkDeviceCap(u.DeviceLimit, u.deviceCap); err != nil {
				return err
			}
		}
		if u.ResetStrategy != strategy {
			u.PeriodStart, u.PeriodEnd = u.ResetStrategy.period(now, now)
		}
		u.ID = id
		u.Status = SettleStatus(u, now)
		if u.Revision, err = nextRevision(ctx, tx); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
UPDATE users SET name = ?, pubkey_b64 = ?, privkey_sealed = ?, expires_at = ?, quota = ?,
    used = ?, last_seen = ?, status = ?, revision = ?, device_limit = ?,
    note = ?, tags = ?, reset_strategy = ?, period_start = ?, period_end = ?, on_hold_days = ? WHERE id = ?`,
			u.Name, u.PubkeyB64, u.PrivkeySealed, unixOrNull(u.ExpiresAt), u.Quota,
			u.Used, unixOrNull(u.LastSeen), string(u.Status), u.Revision, u.DeviceLimit,
			u.Note, encodeTags(u.Tags), string(u.ResetStrategy), u.PeriodStart.Unix(), unixOrNull(u.PeriodEnd), u.OnHoldDays, id)
		if err := classifyUserErr(tx.d, err, u); err != nil {
			return err
		}
		if !slices.Equal(u.Groups, groups) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM user_groups WHERE user_id = ?`, id); err != nil {
				return fmt.Errorf("panel store: clear user groups: %w", err)
			}
			if err := insertUserGroups(ctx, tx, id, workspace, u.Groups); err != nil {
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

// DeleteUser removes the user and records a tombstone at a new revision. A
// user outside sc is ErrNotFound, as an unknown one is.
func (s *Store) DeleteUser(ctx context.Context, sc Scope, id string) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		where, args := sc.where("workspace_id")
		res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ? AND `+where, append([]any{id}, args...)...)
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
		if _, err := tx.ExecContext(ctx, `
INSERT INTO tombstones(id, revision) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET revision = excluded.revision`, id, rev); err != nil {
			return fmt.Errorf("panel store: tombstone: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM node_usage WHERE user_id = ?`, id); err != nil {
			return fmt.Errorf("panel store: delete user usage: %w", err)
		}
		return nil
	})
}

// GetUser fetches a user by ID. A user outside sc is ErrNotFound, as an
// unknown one is.
func (s *Store) GetUser(ctx context.Context, sc Scope, id string) (User, error) {
	u, err := scanUser(queryUserIn(ctx, s.db, sc, id))
	if err != nil {
		return User{}, err
	}
	if u.Groups, err = s.UserGroups(ctx, id); err != nil {
		return User{}, err
	}
	return u, nil
}

// queryUserIn reads user id when its workspace is in sc.
func queryUserIn(ctx context.Context, q execer, sc Scope, id string) *sql.Row {
	where, args := sc.where("workspace_id")
	return q.QueryRowContext(ctx, selectUserSQL+` WHERE id = ? AND `+where, append([]any{id}, args...)...)
}

// CountUsers returns how many users the workspaces in sc hold.
func (s *Store) CountUsers(ctx context.Context, sc Scope) (int, error) {
	where, args := sc.where("workspace_id")
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE `+where, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("panel store: count users: %w", err)
	}
	return n, nil
}

// ListUsers returns the users of the workspaces in sc, oldest first.
func (s *Store) ListUsers(ctx context.Context, sc Scope) ([]User, error) {
	where, args := sc.where("workspace_id")
	return queryUsers(ctx, s.db, selectUserSQL+` WHERE `+where+` ORDER BY created_at, id`, args...)
}

// maxQueryIDs bounds the IDs one IN list holds, well within SQLite's and
// PostgreSQL's limits on bound parameters.
const maxQueryIDs = 500

// UserDeviceIDs returns the IDs of the listed users' devices, keyed by user
// and first seen first as ListDevices orders them; a user without devices
// is absent. It reads them in a few queries however many users there are.
func (s *Store) UserDeviceIDs(ctx context.Context, userIDs []string) (map[string][]string, error) {
	out := map[string][]string{}
	for chunk := range slices.Chunk(userIDs, maxQueryIDs) {
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := s.db.QueryContext(ctx, `SELECT user_id, id FROM devices WHERE user_id IN (`+
			strings.TrimSuffix(strings.Repeat(`?, `, len(chunk)), `, `)+`) ORDER BY user_id, first_seen, id`, args...)
		if err != nil {
			return nil, fmt.Errorf("panel store: list user devices: %w", err)
		}
		for rows.Next() {
			var user, device string
			if err := rows.Scan(&user, &device); err != nil {
				rows.Close()
				return nil, fmt.Errorf("panel store: scan user device: %w", err)
			}
			out[user] = append(out[user], device)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("panel store: list user devices: %w", err)
		}
	}
	return out, nil
}
