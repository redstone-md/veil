// Package storetest opens panel stores for tests: on PostgreSQL when
// VEIL_TEST_POSTGRES_URL is set, else on a SQLite file.
package storetest

import (
	"path/filepath"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
)

// Open opens an empty store that is closed when the test ends.
func Open(t testing.TB) *store.Store {
	t.Helper()
	dsn := pgtest.URL(t)
	if dsn == "" {
		dsn = filepath.Join(t.TempDir(), "panel.db")
	}
	s, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}
