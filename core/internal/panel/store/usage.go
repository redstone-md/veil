package store

import (
	"context"
	"fmt"
)

// NodeBytes is one node's share of a user's usage.
type NodeBytes struct {
	NodeID string `json:"node_id"`
	Bytes  int64  `json:"bytes"`
}

// UsageByNode returns per-node usage for month ("YYYY-MM", UTC), keyed by
// user ID.
func (s *Store) UsageByNode(ctx context.Context, month string) (map[string][]NodeBytes, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT user_id, node_id, bytes FROM node_usage WHERE month = ? ORDER BY user_id, node_id`, month)
	if err != nil {
		return nil, fmt.Errorf("panel store: usage by node: %w", err)
	}
	defer rows.Close()
	out := make(map[string][]NodeBytes)
	for rows.Next() {
		var userID string
		var nb NodeBytes
		if err := rows.Scan(&userID, &nb.NodeID, &nb.Bytes); err != nil {
			return nil, fmt.Errorf("panel store: scan usage: %w", err)
		}
		out[userID] = append(out[userID], nb)
	}
	return out, rows.Err()
}
