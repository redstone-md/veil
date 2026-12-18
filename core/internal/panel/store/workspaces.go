package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// DefaultWorkspace is the ID of the built-in workspace that migration v13
// gave every existing user and group. It cannot be removed.
const DefaultWorkspace = "default"

// workspaceIDPrefix starts the ID of every workspace but the default one.
const workspaceIDPrefix = "ws-"

// Errors of workspaces and their quotas.
var (
	ErrDefaultWorkspace  = errors.New("panel store: the default workspace cannot be removed")
	ErrWorkspaceNotEmpty = errors.New("panel store: workspace has users, groups or admins")
	ErrBadQuota          = errors.New("panel store: invalid workspace quota")
	ErrQuotaUsers        = errors.New("panel store: workspace user limit reached")
	ErrQuotaTraffic      = errors.New("panel store: workspace monthly traffic limit reached")
	ErrQuotaDevices      = errors.New("panel store: device limit above the workspace cap")
	ErrQuotaGroups       = errors.New("panel store: workspace group limit reached")
	ErrGroupWorkspace    = errors.New("panel store: group belongs to another workspace")
	ErrNoWorkspaceGroup  = errors.New("panel store: workspace has no group")
	ErrUnknownWorkspace  = errors.New("panel store: unknown workspace")
)

// Workspace is a tenant: a set of users and groups with its own admins and
// quotas. Nodes belong to the panel and serve the groups of any workspace.
type Workspace struct {
	ID, Name  string
	CreatedAt time.Time
	Quota     WorkspaceQuota
	Usage     WorkspaceUsage // set by GetWorkspace and ListWorkspaces
}

// WorkspaceQuota limits a workspace; a nil field is no limit.
type WorkspaceQuota struct {
	MaxUsers        *int
	MaxTrafficBytes *int64 // per UTC calendar month; reached, no new users
	MaxDeviceLimit  *int   // the highest device limit a user may have, 1 or more
	MaxGroups       *int
}

// check reports ErrBadQuota for a negative limit or a device cap below 1.
func (q WorkspaceQuota) check() error {
	if (q.MaxUsers != nil && *q.MaxUsers < 0) || (q.MaxTrafficBytes != nil && *q.MaxTrafficBytes < 0) ||
		(q.MaxDeviceLimit != nil && *q.MaxDeviceLimit < 1) || (q.MaxGroups != nil && *q.MaxGroups < 0) {
		return ErrBadQuota
	}
	return nil
}

// WorkspaceUsage is what a workspace holds against its quota.
type WorkspaceUsage struct {
	Users, Groups int
	TrafficBytes  int64 // this UTC month
}

const selectWorkspaceSQL = `SELECT id, name, created_at, max_users, max_traffic_bytes, max_device_limit, max_groups,
    (SELECT COUNT(*) FROM users WHERE users.workspace_id = workspaces.id),
    (SELECT COUNT(*) FROM groups WHERE groups.workspace_id = workspaces.id) FROM workspaces`

func scanWorkspace(r rowScanner) (Workspace, error) {
	var (
		w                      Workspace
		created                int64
		users, devices, groups sql.NullInt64
		traffic                sql.NullInt64
		userCount, groupCount  int
	)
	err := r.Scan(&w.ID, &w.Name, &created, &users, &traffic, &devices, &groups, &userCount, &groupCount)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	if err != nil {
		return Workspace{}, fmt.Errorf("panel store: scan workspace: %w", err)
	}
	w.CreatedAt = time.Unix(created, 0)
	w.Quota = WorkspaceQuota{MaxUsers: intOrNil(users), MaxDeviceLimit: intOrNil(devices), MaxGroups: intOrNil(groups)}
	if traffic.Valid {
		w.Quota.MaxTrafficBytes = &traffic.Int64
	}
	w.Usage.Users, w.Usage.Groups = userCount, groupCount
	return w, nil
}

// CreateWorkspace adds an empty workspace. A taken name is
// ErrDuplicateName, an invalid quota ErrBadQuota.
func (s *Store) CreateWorkspace(ctx context.Context, name string, q WorkspaceQuota, now time.Time) (Workspace, error) {
	if err := q.check(); err != nil {
		return Workspace{}, err
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Workspace{}, fmt.Errorf("panel store: generate workspace id: %w", err)
	}
	w := Workspace{ID: workspaceIDPrefix + hex.EncodeToString(b[:]), Name: name, CreatedAt: time.Unix(now.Unix(), 0), Quota: q}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO workspaces(id, name, created_at, max_users, max_traffic_bytes, max_device_limit, max_groups)
VALUES (?, ?, ?, ?, ?, ?, ?)`, w.ID, name, now.Unix(), q.MaxUsers, q.MaxTrafficBytes, q.MaxDeviceLimit, q.MaxGroups)
	if err := classifyWorkspaceErr(s.db.d, err, name); err != nil {
		return Workspace{}, err
	}
	return w, nil
}

// UpdateWorkspace applies fn to the workspace's name and quota and saves
// them. A changed device cap is applied to the workspace's users at once
// (see applyDeviceCap). An unknown workspace is ErrNotFound.
func (s *Store) UpdateWorkspace(ctx context.Context, id string, now time.Time, fn func(*Workspace)) (Workspace, error) {
	var out Workspace
	err := s.inTx(ctx, func(tx *sqlTx) error {
		w, err := getWorkspace(ctx, tx, id, now)
		if err != nil {
			return err
		}
		oldCap := w.Quota.MaxDeviceLimit
		fn(&w)
		w.ID = id
		if err := w.Quota.check(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
UPDATE workspaces SET name = ?, max_users = ?, max_traffic_bytes = ?, max_device_limit = ?, max_groups = ? WHERE id = ?`,
			w.Name, w.Quota.MaxUsers, w.Quota.MaxTrafficBytes, w.Quota.MaxDeviceLimit, w.Quota.MaxGroups, id)
		if err := classifyWorkspaceErr(tx.d, err, w.Name); err != nil {
			return err
		}
		if !sameLimit(oldCap, w.Quota.MaxDeviceLimit) {
			if err := applyDeviceCap(ctx, tx, id, w.Quota.MaxDeviceLimit); err != nil {
				return err
			}
		}
		out = w
		return nil
	})
	return out, err
}

// applyDeviceCap puts the workspace's users under a new device cap, nil
// for none, at a new revision so nodes enforce it: an explicit limit that
// is unlimited or above the cap is lowered to it, and the users following
// the panel default, whose effective limit the cap bounds, are sent again.
func applyDeviceCap(ctx context.Context, tx *sqlTx, workspace string, limit *int) error {
	rev, err := nextRevision(ctx, tx)
	if err != nil {
		return err
	}
	if limit != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET device_limit = ?, revision = ?
WHERE workspace_id = ? AND (device_limit = 0 OR device_limit > ?)`, *limit, rev, workspace, *limit); err != nil {
			return fmt.Errorf("panel store: cap device limits: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET revision = ? WHERE workspace_id = ? AND device_limit IS NULL`,
		rev, workspace); err != nil {
		return fmt.Errorf("panel store: resend default-limit users: %w", err)
	}
	return nil
}

// DeleteWorkspace removes an empty workspace with its notification
// channels. The default workspace is ErrDefaultWorkspace; one that still
// has users, groups or admins with a role in it is ErrWorkspaceNotEmpty,
// so no admin is left without access by accident.
func (s *Store) DeleteWorkspace(ctx context.Context, id string) error {
	if id == DefaultWorkspace {
		return ErrDefaultWorkspace
	}
	return s.inTx(ctx, func(tx *sqlTx) error {
		w, err := getWorkspace(ctx, tx, id, time.Now())
		if err != nil {
			return err
		}
		var admins int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_workspace_roles WHERE workspace_id = ?`, id).Scan(&admins); err != nil {
			return fmt.Errorf("panel store: count workspace admins: %w", err)
		}
		if w.Usage.Users > 0 || w.Usage.Groups > 0 || admins > 0 {
			return ErrWorkspaceNotEmpty
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM workspaces WHERE id = ?`, id); err != nil {
			return fmt.Errorf("panel store: delete workspace: %w", err)
		}
		return nil
	})
}

// GetWorkspace returns a workspace with its usage at now.
func (s *Store) GetWorkspace(ctx context.Context, id string, now time.Time) (Workspace, error) {
	return getWorkspace(ctx, s.db, id, now)
}

func getWorkspace(ctx context.Context, q execer, id string, now time.Time) (Workspace, error) {
	w, err := scanWorkspace(q.QueryRowContext(ctx, selectWorkspaceSQL+` WHERE id = ?`, id))
	if err != nil {
		return Workspace{}, err
	}
	w.Usage.TrafficBytes, err = workspaceMonthBytes(ctx, q, id, now)
	return w, err
}

// ListWorkspaces returns the workspaces of sc with their usage at now,
// oldest first.
func (s *Store) ListWorkspaces(ctx context.Context, sc Scope, now time.Time) ([]Workspace, error) {
	where, args := sc.where("id")
	rows, err := s.db.QueryContext(ctx, selectWorkspaceSQL+` WHERE `+where+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("panel store: list workspaces: %w", err)
	}
	var out []Workspace
	for rows.Next() {
		w, err := scanWorkspace(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("panel store: list workspaces: %w", err)
	}
	for i := range out {
		if out[i].Usage.TrafficBytes, err = workspaceMonthBytes(ctx, s.db, out[i].ID, now); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CountWorkspaces returns how many workspaces exist, the default included.
func (s *Store) CountWorkspaces(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspaces`).Scan(&n); err != nil {
		return 0, fmt.Errorf("panel store: count workspaces: %w", err)
	}
	return n, nil
}

// Object kinds ObjectWorkspace knows.
const (
	ObjectUser    = "user"
	ObjectGroup   = "group"
	ObjectChannel = "channel"
)

// ObjectWorkspace returns the workspace a user, group or notification
// channel belongs to; "" for a panel-wide channel. An unknown object is
// ErrNotFound.
func (s *Store) ObjectWorkspace(ctx context.Context, kind, id string) (string, error) {
	query := map[string]string{
		ObjectUser:    `SELECT workspace_id FROM users WHERE id = ?`,
		ObjectGroup:   `SELECT workspace_id FROM groups WHERE id = ?`,
		ObjectChannel: `SELECT COALESCE(workspace_id, '') FROM notify_channels WHERE id = ?`,
	}[kind]
	if query == "" {
		return "", fmt.Errorf("panel store: unknown object kind %q", kind)
	}
	var ws string
	err := s.db.QueryRowContext(ctx, query, id).Scan(&ws)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("panel store: object workspace: %w", err)
	}
	return ws, nil
}

func classifyWorkspaceErr(d *dialect, err error, name string) error {
	switch {
	case err == nil:
		return nil
	case d.isUnique(err, "workspaces.name"):
		return fmt.Errorf("%w: %s", ErrDuplicateName, name)
	default:
		return fmt.Errorf("panel store: write workspace: %w", err)
	}
}
