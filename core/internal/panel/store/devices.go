package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// Device is one of a user's devices, identified by the hash its app sends.
// Times are unix seconds.
type Device struct {
	UserID, ID, Name, LastNodeID string
	FirstSeen, LastSeen          int64
}

// EffectiveLimit is how many devices u may have: the user's override when
// set, else the panel default, held to the workspace's device cap. 0 means
// unlimited. An override is within the cap already (see checkDeviceCap), so
// the cap only ever lowers the default.
func EffectiveLimit(u User, d Defaults) int {
	limit := d.DeviceLimit
	if u.DeviceLimit != nil {
		limit = *u.DeviceLimit
	}
	if c := u.deviceCap; c != nil && (limit == 0 || limit > *c) {
		return *c
	}
	return limit
}

// ListDevices returns a user's devices, first seen first. A user outside
// sc has none, as an unknown one has.
func (s *Store) ListDevices(ctx context.Context, sc Scope, userID string) ([]Device, error) {
	where, args := sc.where("u.workspace_id")
	rows, err := s.db.QueryContext(ctx, `
SELECT d.user_id, d.id, d.name, d.last_node, d.first_seen, d.last_seen FROM devices d JOIN users u ON u.id = d.user_id
WHERE d.user_id = ? AND `+where+` ORDER BY d.first_seen, d.id`, append([]any{userID}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("panel store: list devices: %w", err)
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.UserID, &d.ID, &d.Name, &d.LastNodeID, &d.FirstSeen, &d.LastSeen); err != nil {
			return nil, fmt.Errorf("panel store: scan device: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeviceCounts returns how many devices each user of the workspaces in sc
// has, keyed by user ID; a user without devices is absent.
func (s *Store) DeviceCounts(ctx context.Context, sc Scope) (map[string]int, error) {
	where, args := sc.where("u.workspace_id")
	rows, err := s.db.QueryContext(ctx, `
SELECT d.user_id, COUNT(*) FROM devices d JOIN users u ON u.id = d.user_id WHERE `+where+` GROUP BY d.user_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("panel store: count devices: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var (
			id string
			n  int
		)
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("panel store: count devices: %w", err)
		}
		out[id] = n
	}
	return out, rows.Err()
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

// RemoveDevice frees a device's slot at a new revision, so nodes close its
// sessions. It is not a ban: the device can take a free slot again. An
// unknown device, or one of a user outside sc, is ErrNotFound.
func (s *Store) RemoveDevice(ctx context.Context, sc Scope, userID, deviceID string) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		where, args := sc.where("workspace_id")
		res, err := tx.ExecContext(ctx, `
DELETE FROM devices WHERE user_id = ? AND id = ? AND user_id IN (SELECT id FROM users WHERE `+where+`)`,
			append([]any{userID, deviceID}, args...)...)
		if err != nil {
			return fmt.Errorf("panel store: remove device: %w", err)
		}
		if err := notFoundIfZero(res); err != nil {
			return err
		}
		return bumpUserRevision(ctx, tx, userID)
	})
}

// RecordDevices applies the devices a node saw, in order, in one transaction.
// A known device gets its name, last-seen time and node updated. An unknown
// one takes a free slot under the user's EffectiveLimit, at a new revision
// for the user; with no slot left it is listed in rejected and not stored, so
// of two new devices racing on two nodes the earlier report wins. Times are
// the device's SeenAt, or now when the node sent none. Unknown users are
// skipped.
func (s *Store) RecordDevices(ctx context.Context, nodeID string, seen []panelsync.DeviceSeen, now time.Time) (rejected []panelsync.DeviceRef, err error) {
	err = s.inTx(ctx, func(tx *sqlTx) error {
		rejected = nil
		defaults, err := getDefaults(ctx, tx)
		if err != nil {
			return err
		}
		for _, dev := range seen {
			at := dev.SeenAt
			if at == 0 {
				at = now.Unix()
			}
			res, err := tx.ExecContext(ctx, `
UPDATE devices SET name = ?, last_seen = CASE WHEN last_seen > ? THEN last_seen ELSE ? END, last_node = ?
WHERE user_id = ? AND id = ?`,
				dev.Name, at, at, nodeID, dev.UserID, dev.ID)
			if err != nil {
				return fmt.Errorf("panel store: update device: %w", err)
			}
			known, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("panel store: rows affected: %w", err)
			}
			if known > 0 {
				continue
			}
			var (
				limit, deviceCap sql.NullInt64
				count            int
			)
			err = tx.QueryRowContext(ctx, `
SELECT device_limit, (SELECT max_device_limit FROM workspaces WHERE workspaces.id = users.workspace_id),
    (SELECT COUNT(*) FROM devices WHERE user_id = users.id) FROM users WHERE id = ?`,
				dev.UserID).Scan(&limit, &deviceCap, &count)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("panel store: lookup device user: %w", err)
			}
			if allowed := EffectiveLimit(User{DeviceLimit: intOrNil(limit), deviceCap: intOrNil(deviceCap)}, defaults); allowed != 0 && count >= allowed {
				rejected = append(rejected, panelsync.DeviceRef{UserID: dev.UserID, ID: dev.ID})
				continue
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO devices(user_id, id, name, first_seen, last_seen, last_node) VALUES (?, ?, ?, ?, ?, ?)`,
				dev.UserID, dev.ID, dev.Name, at, at, nodeID); err != nil {
				return fmt.Errorf("panel store: add device: %w", err)
			}
			if err := bumpUserRevision(ctx, tx, dev.UserID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rejected, nil
}

func intOrNil(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}
