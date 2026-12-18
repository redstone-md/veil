package store

import (
	"context"
	"fmt"
	"slices"
)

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
