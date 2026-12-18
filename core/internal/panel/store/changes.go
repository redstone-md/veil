package store

import (
	"context"
	"fmt"
)

// Changes returns what changed after revision since for node nodeID, plus
// the current revision; the node's groups are read with them, so a change
// of groups is either in the answer or at a later revision. A changed user
// in one of the node's groups is in changed; one in none of them is in
// deleted, so a node drops a user who left its groups (a user it never held
// is a no-op there). since == 0 means a full sync: every user of the groups
// and no deletions. An unknown node has no groups.
func (s *Store) Changes(ctx context.Context, since int64, nodeID string) (changed []User, deleted []string, revision int64, err error) {
	err = s.inTx(ctx, func(tx *sqlTx) error {
		changed, deleted = nil, nil
		var err error
		if revision, err = currentRevision(ctx, tx); err != nil {
			return err
		}
		groupIDs, err := nodeGroups(ctx, tx, nodeID)
		if err != nil {
			return err
		}
		all, err := queryUsers(ctx, tx, selectUserSQL+` WHERE revision > ? ORDER BY revision`, since)
		if err != nil {
			return err
		}
		for _, u := range all {
			switch {
			case SharesGroup(u.Groups, groupIDs):
				changed = append(changed, u)
			case since > 0:
				deleted = append(deleted, u.ID)
			}
		}
		if since == 0 {
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM tombstones WHERE revision > ? ORDER BY revision`, since)
		if err != nil {
			return fmt.Errorf("panel store: tombstones: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return fmt.Errorf("panel store: scan tombstone: %w", err)
			}
			deleted = append(deleted, id)
		}
		return rows.Err()
	})
	return changed, deleted, revision, err
}
