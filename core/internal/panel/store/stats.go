package store

import (
	"context"
	"fmt"

	"github.com/redstone-md/veil/core/internal/users"
)

// UserStatusCounts returns how many users are in each status; statuses no
// user is in are absent.
func (s *Store) UserStatusCounts(ctx context.Context) (map[users.Status]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM users GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("panel store: count users: %w", err)
	}
	defer rows.Close()
	out := map[users.Status]int{}
	for rows.Next() {
		var st users.Status
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, fmt.Errorf("panel store: scan user count: %w", err)
		}
		out[st] = n
	}
	return out, rows.Err()
}

// MonthBytes returns every byte counted in month ("YYYY-MM", UTC) across
// all users and nodes, whatever each user's reset strategy.
func (s *Store) MonthBytes(ctx context.Context, month string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(bytes), 0) FROM node_usage WHERE month = ?`, month).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("panel store: month bytes: %w", err)
	}
	return n, nil
}

// BytesTotal returns every byte the panel has recorded since its history
// began; it only grows.
func (s *Store) BytesTotal(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM meta WHERE key = 'bytes_total'), 0)`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("panel store: bytes total: %w", err)
	}
	return n, nil
}
