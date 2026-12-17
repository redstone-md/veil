package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Group is a set of nodes, such as "Germany". A node and a user are each in
// one or more groups; a node serves the users of every group it is in.
type Group struct {
	ID, Name  string
	CreatedAt int64 // unix seconds
}

// groupIDPrefix starts every group ID, matching the IDs migration v4 makes.
const groupIDPrefix = "grp-"

// CreateGroup adds an empty group. A taken name is ErrDuplicateName.
func (s *Store) CreateGroup(ctx context.Context, name string, now time.Time) (Group, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Group{}, fmt.Errorf("panel store: generate group id: %w", err)
	}
	g := Group{ID: groupIDPrefix + hex.EncodeToString(b[:]), Name: name, CreatedAt: now.Unix()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO groups(id, name, created_at) VALUES (?, ?, ?)`, g.ID, g.Name, g.CreatedAt)
	if err := classifyGroupErr(s.db.d, err, name); err != nil {
		return Group{}, err
	}
	return g, nil
}

// RenameGroup changes a group's name. A taken name is ErrDuplicateName.
func (s *Store) RenameGroup(ctx context.Context, id, name string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE groups SET name = ? WHERE id = ?`, name, id)
	if err := classifyGroupErr(s.db.d, err, name); err != nil {
		return err
	}
	return notFoundIfZero(res)
}

// DeleteGroup removes a group that no node is in. A group with nodes is
// ErrGroupNotEmpty and the default group ErrDefaultGroup. Its users leave it
// at a new revision each, and join tokens not yet redeemed for it are
// deleted, so their commands stop working.
func (s *Store) DeleteGroup(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		if err := requireGroup(ctx, tx, id); err != nil {
			return err
		}
		d, err := getDefaults(ctx, tx)
		if err != nil {
			return err
		}
		if d.GroupID == id {
			return ErrDefaultGroup
		}
		var nodes int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM node_groups WHERE group_id = ?`, id).Scan(&nodes); err != nil {
			return fmt.Errorf("panel store: count group nodes: %w", err)
		}
		if nodes > 0 {
			return ErrGroupNotEmpty
		}
		members, err := groupsByUser(ctx, tx, ` WHERE ug.group_id = ?`, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM user_groups WHERE group_id = ?`, id); err != nil {
			return fmt.Errorf("panel store: delete group members: %w", err)
		}
		for userID := range members {
			if err := bumpUserRevision(ctx, tx, userID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM join_tokens WHERE group_id = ? AND used_at IS NULL`, id); err != nil {
			return fmt.Errorf("panel store: delete group join tokens: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM groups WHERE id = ?`, id); err != nil {
			return fmt.Errorf("panel store: delete group: %w", err)
		}
		return nil
	})
}

// ListGroups returns every group, oldest first.
func (s *Store) ListGroups(ctx context.Context) ([]Group, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, created_at FROM groups ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("panel store: list groups: %w", err)
	}
	defer rows.Close()
	var out []Group
	for rows.Next() {
		var g Group
		if err := rows.Scan(&g.ID, &g.Name, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("panel store: scan group: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// UserGroups returns the IDs of a user's groups, in ListGroups order.
func (s *Store) UserGroups(ctx context.Context, userID string) ([]string, error) {
	return userGroups(ctx, s.db, userID)
}

func userGroups(ctx context.Context, q execer, userID string) ([]string, error) {
	m, err := groupsByUser(ctx, q, ` WHERE ug.user_id = ?`, userID)
	return m[userID], err
}

// SetNodeGroups puts a node in exactly the groups groupIDs and makes it owe
// a full sync, since the users it should hold change wholesale. The change
// takes a new revision, so the snapshot's revision is above any the node
// held before and a node that lost the snapshot cannot pass for one that
// confirmed it. The groups it is already in change nothing. No group is
// ErrNoGroups; an unknown node or group is ErrNotFound.
func (s *Store) SetNodeGroups(ctx context.Context, nodeID string, groupIDs []string) error {
	if len(groupIDs) == 0 {
		return ErrNoGroups
	}
	return s.inTx(ctx, func(tx *sqlTx) error {
		current, err := nodeGroups(ctx, tx, nodeID)
		if err != nil {
			return err
		}
		want := slices.Compact(slices.Sorted(slices.Values(groupIDs)))
		if len(current) > 0 && slices.Equal(slices.Sorted(slices.Values(current)), want) {
			return nil
		}
		rev, err := nextRevision(ctx, tx)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE nodes SET groups_rev = ?, full_sync_rev = 0 WHERE id = ?`, rev, nodeID)
		if err != nil {
			return fmt.Errorf("panel store: set node groups: %w", err)
		}
		if err := notFoundIfZero(res); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM node_groups WHERE node_id = ?`, nodeID); err != nil {
			return fmt.Errorf("panel store: clear node groups: %w", err)
		}
		return insertNodeGroups(ctx, tx, nodeID, groupIDs)
	})
}

// FullSyncAnswered records that a full snapshot (Changes from 0) was
// answered at revision rev. It does nothing when the node owes no snapshot
// or its groups changed after the snapshot was read.
func (s *Store) FullSyncAnswered(ctx context.Context, nodeID string, rev int64) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE nodes SET full_sync_rev = ? WHERE id = ? AND groups_rev <= ? AND full_sync_rev IS NOT NULL`, rev, nodeID, rev)
	if err != nil {
		return fmt.Errorf("panel store: record full sync: %w", err)
	}
	return nil
}

// ClearFullSync drops a node's full-sync requirement once it confirms the
// snapshot answered at revision answeredRev. It does nothing when a newer
// move made the node owe another snapshot.
func (s *Store) ClearFullSync(ctx context.Context, nodeID string, answeredRev int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE nodes SET full_sync_rev = NULL WHERE id = ? AND full_sync_rev = ?`, nodeID, answeredRev)
	if err != nil {
		return fmt.Errorf("panel store: clear full sync: %w", err)
	}
	return nil
}

// requireGroup returns ErrNotFound unless the group exists.
func requireGroup(ctx context.Context, q execer, id string) error {
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM groups WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: group %s", ErrNotFound, id)
	}
	if err != nil {
		return fmt.Errorf("panel store: lookup group: %w", err)
	}
	return nil
}

// insertUserGroups adds the user to each group; a repeated ID is added once.
func insertUserGroups(ctx context.Context, tx *sqlTx, userID string, groupIDs []string) error {
	for _, id := range groupIDs {
		if err := requireGroup(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_groups(user_id, group_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, userID, id); err != nil {
			return fmt.Errorf("panel store: add user group: %w", err)
		}
	}
	return nil
}

// insertNodeGroups adds the node to each group; a repeated ID is added once.
func insertNodeGroups(ctx context.Context, tx *sqlTx, nodeID string, groupIDs []string) error {
	for _, id := range groupIDs {
		if err := requireGroup(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO node_groups(node_id, group_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, nodeID, id); err != nil {
			return fmt.Errorf("panel store: add node group: %w", err)
		}
	}
	return nil
}

// nodeGroups returns the IDs of a node's groups.
func nodeGroups(ctx context.Context, q execer, nodeID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT group_id FROM node_groups WHERE node_id = ?`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("panel store: query node groups: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("panel store: scan node group: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SharesGroup reports whether the two lists of group IDs have one in common.
func SharesGroup(a, b []string) bool {
	return slices.ContainsFunc(a, func(id string) bool { return slices.Contains(b, id) })
}

// groupsByUser maps user IDs to their group IDs, in ListGroups order. filter
// is a WHERE clause over user_groups (as ug), or empty for every user.
func groupsByUser(ctx context.Context, q execer, filter string, args ...any) (map[string][]string, error) {
	rows, err := q.QueryContext(ctx, `
SELECT ug.user_id, ug.group_id FROM user_groups ug JOIN groups g ON g.id = ug.group_id`+filter+`
ORDER BY g.created_at, g.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("panel store: query user groups: %w", err)
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var userID, groupID string
		if err := rows.Scan(&userID, &groupID); err != nil {
			return nil, fmt.Errorf("panel store: scan user group: %w", err)
		}
		out[userID] = append(out[userID], groupID)
	}
	return out, rows.Err()
}

// bumpUserRevision gives an existing user the next revision, so nodes pick
// up a change stored outside the users row. An unknown user is ErrNotFound.
func bumpUserRevision(ctx context.Context, tx *sqlTx, userID string) error {
	rev, err := nextRevision(ctx, tx)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE users SET revision = ? WHERE id = ?`, rev, userID)
	if err != nil {
		return fmt.Errorf("panel store: bump user revision: %w", err)
	}
	return notFoundIfZero(res)
}

func classifyGroupErr(d *dialect, err error, name string) error {
	switch {
	case err == nil:
		return nil
	case d.isUnique(err, "groups.name"):
		return fmt.Errorf("%w: %s", ErrDuplicateName, name)
	default:
		return fmt.Errorf("panel store: write group: %w", err)
	}
}
