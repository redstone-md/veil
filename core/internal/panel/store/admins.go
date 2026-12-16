package store

import (
	"context"
	"fmt"
)

// HasAdmin reports whether at least one admin login exists.
func (s *Store) HasAdmin(ctx context.Context) (bool, error) {
	var ok bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM admins)`).Scan(&ok); err != nil {
		return false, fmt.Errorf("panel store: count admins: %w", err)
	}
	return ok, nil
}
