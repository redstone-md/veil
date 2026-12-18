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
// one or more groups; a node serves the users of every group it is in. A
// group belongs to one workspace, whose users alone may join it; a node may
// be in groups of several workspaces.
type Group struct {
	ID, Name  string
	CreatedAt int64 // unix seconds
	Workspace string
}

// groupIDPrefix starts every group ID, matching the IDs migration v4 makes.
const groupIDPrefix = "grp-"

// CreateGroup adds an empty group to workspace ("" is DefaultWorkspace).
// A taken name is ErrDuplicateName, a workspace at its group quota
// ErrQuotaGroups and an unknown workspace ErrUnknownWorkspace.
func (s *Store) CreateGroup(ctx context.Context, name, workspace string, now time.Time) (Group, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Group{}, fmt.Errorf("panel store: generate group id: %w", err)
	}
	if workspace == "" {
		workspace = DefaultWorkspace
	}
	g := Group{ID: groupIDPrefix + hex.EncodeToString(b[:]), Name: name, CreatedAt: now.Unix(), Workspace: workspace}
	err := s.inTx(ctx, func(tx *sqlTx) error {
		if err := admitGroup(ctx, tx, workspace); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO groups(id, name, created_at, workspace_id) VALUES (?, ?, ?, ?)`,
			g.ID, g.Name, g.CreatedAt, g.Workspace)
		return classifyGroupErr(tx.d, err, name)
	})
	if err != nil {
		return Group{}, err
	}
	return g, nil
}

// RenameGroup changes a group's name. A taken name is ErrDuplicateName; a
// group outside sc is ErrNotFound, as an unknown one is.
func (s *Store) RenameGroup(ctx context.Context, sc Scope, id, name string) error {
	where, args := sc.where("workspace_id")
	res, err := s.db.ExecContext(ctx, `UPDATE groups SET name = ? WHERE id = ? AND `+where, append([]any{name, id}, args...)...)
	if err := classifyGroupErr(s.db.d, err, name); err != nil {
		return err
	}
	return notFoundIfZero(res)
}

// DeleteGroup removes a group that no node is in. A group with nodes is
// ErrGroupNotEmpty and the default group ErrDefaultGroup. Its users leave it
// at a new revision each, and join tokens not yet redeemed for it are
// deleted, so their commands stop working. A group outside sc is
// ErrNotFound, as an unknown one is.
func (s *Store) DeleteGroup(ctx context.Context, sc Scope, id string) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		if err := requireGroupInScope(ctx, tx, sc, id); err != nil {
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

// ListGroups returns the groups of the workspaces in sc, oldest first.
func (s *Store) ListGroups(ctx context.Context, sc Scope) ([]Group, error) {
	where, args := sc.where("workspace_id")
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, created_at, workspace_id FROM groups WHERE `+where+`
ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("panel store: list groups: %w", err)
	}
	defer rows.Close()
	var out []Group
	for rows.Next() {
		var g Group
		if err := rows.Scan(&g.ID, &g.Name, &g.CreatedAt, &g.Workspace); err != nil {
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

// requireGroup returns ErrNotFound unless the group exists.
func requireGroup(ctx context.Context, q execer, id string) error {
	return requireGroupInScope(ctx, q, AllWorkspaces(), id)
}

// requireGroupInScope returns ErrNotFound unless group id exists in sc.
func requireGroupInScope(ctx context.Context, q execer, sc Scope, id string) error {
	where, args := sc.where("workspace_id")
	var one int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM groups WHERE id = ? AND `+where, append([]any{id}, args...)...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: group %s", ErrNotFound, id)
	}
	if err != nil {
		return fmt.Errorf("panel store: lookup group: %w", err)
	}
	return nil
}

// insertUserGroups adds the user to each group, which must be of the
// user's workspace; a repeated ID is added once.
func insertUserGroups(ctx context.Context, tx *sqlTx, userID, workspace string, groupIDs []string) error {
	for _, id := range groupIDs {
		if err := requireGroupIn(ctx, tx, id, workspace); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_groups(user_id, group_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, userID, id); err != nil {
			return fmt.Errorf("panel store: add user group: %w", err)
		}
	}
	return nil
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
