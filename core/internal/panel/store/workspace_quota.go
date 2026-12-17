package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// monthStart is the start of the UTC calendar month that holds now.
func monthStart(now time.Time) int64 {
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Unix()
}

// workspaceMonthBytes returns the bytes the workspace's users moved in the
// UTC month that holds now, from usage history.
func workspaceMonthBytes(ctx context.Context, q execer, id string, now time.Time) (int64, error) {
	start := monthStart(now)
	wm, err := rolledDay(ctx, q)
	if err != nil {
		return 0, err
	}
	var n int64
	err = q.QueryRowContext(ctx, `SELECT COALESCE(SUM(bytes), 0) FROM (`+bucketSource(day)+`) b
WHERE scope = 'w' AND id = ?`, start, wm, max(start, wm), id).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("panel store: workspace month bytes: %w", err)
	}
	return n, nil
}

// admitUser checks a new user u against its workspace's quotas at now:
// the user count, the month's traffic and the device cap. A user with no
// device limit of their own in a workspace with a cap gets the panel
// default capped, so the cap holds whatever the default becomes. An
// unknown workspace is ErrUnknownWorkspace.
func admitUser(ctx context.Context, tx *sqlTx, u *User, defaultLimit int, now time.Time) error {
	w, err := getWorkspace(ctx, tx, u.Workspace, now)
	if errors.Is(err, ErrNotFound) {
		return fmt.Errorf("%w: %s", ErrUnknownWorkspace, u.Workspace)
	}
	if err != nil {
		return err
	}
	q := w.Quota
	switch {
	case q.MaxUsers != nil && w.Usage.Users >= *q.MaxUsers:
		return ErrQuotaUsers
	case q.MaxTrafficBytes != nil && w.Usage.TrafficBytes >= *q.MaxTrafficBytes:
		return ErrQuotaTraffic
	case q.MaxDeviceLimit == nil:
		return nil
	case u.DeviceLimit == nil:
		limit := defaultLimit
		if limit == 0 || limit > *q.MaxDeviceLimit {
			limit = *q.MaxDeviceLimit
		}
		u.DeviceLimit = &limit
		return nil
	}
	return checkDeviceCap(u.DeviceLimit, q.MaxDeviceLimit)
}

// checkDeviceCap returns ErrQuotaDevices when limit breaks the cap: no
// limit of its own, unlimited (0) or above it.
func checkDeviceCap(limit, maxLimit *int) error {
	if maxLimit != nil && (limit == nil || *limit == 0 || *limit > *maxLimit) {
		return ErrQuotaDevices
	}
	return nil
}

// workspaceDeviceCap returns the workspace's device cap, nil for none.
func workspaceDeviceCap(ctx context.Context, tx *sqlTx, workspace string) (*int, error) {
	var limit sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT max_device_limit FROM workspaces WHERE id = ?`, workspace).Scan(&limit)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("panel store: workspace device cap: %w", err)
	}
	return intOrNil(limit), nil
}

// workspaceDefaultGroup returns the group a new user of the workspace
// joins when none is given: the panel's default group when it is in the
// workspace, else the workspace's oldest group. A workspace without groups
// is ErrNoWorkspaceGroup.
func workspaceDefaultGroup(ctx context.Context, tx *sqlTx, workspace, panelDefault string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM groups WHERE workspace_id = ?
ORDER BY CASE WHEN id = ? THEN 0 ELSE 1 END, created_at, id LIMIT 1`, workspace, panelDefault).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoWorkspaceGroup
	}
	if err != nil {
		return "", fmt.Errorf("panel store: workspace default group: %w", err)
	}
	return id, nil
}

// requireGroupIn returns ErrNotFound unless the group exists, and
// ErrGroupWorkspace unless it belongs to workspace.
func requireGroupIn(ctx context.Context, q execer, id, workspace string) error {
	var ws string
	err := q.QueryRowContext(ctx, `SELECT workspace_id FROM groups WHERE id = ?`, id).Scan(&ws)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: group %s", ErrNotFound, id)
	case err != nil:
		return fmt.Errorf("panel store: lookup group: %w", err)
	case ws != workspace:
		return ErrGroupWorkspace
	}
	return nil
}

// admitGroup checks a new group of the workspace against its group quota.
// An unknown workspace is ErrUnknownWorkspace.
func admitGroup(ctx context.Context, tx *sqlTx, workspace string) error {
	var (
		maxGroups sql.NullInt64
		count     int
	)
	err := tx.QueryRowContext(ctx, `SELECT max_groups, (SELECT COUNT(*) FROM groups WHERE workspace_id = workspaces.id)
FROM workspaces WHERE id = ?`, workspace).Scan(&maxGroups, &count)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: %s", ErrUnknownWorkspace, workspace)
	case err != nil:
		return fmt.Errorf("panel store: workspace group quota: %w", err)
	case maxGroups.Valid && int64(count) >= maxGroups.Int64:
		return ErrQuotaGroups
	}
	return nil
}
