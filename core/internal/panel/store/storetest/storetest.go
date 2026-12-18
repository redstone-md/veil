// Package storetest opens panel stores for tests: on PostgreSQL when
// VEIL_TEST_POSTGRES_URL is set, else on a SQLite file.
package storetest

import (
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
)

// Open opens an empty store that is closed when the test ends.
func Open(t testing.TB) *store.Store {
	t.Helper()
	s, err := store.Open(pgtest.DSN(t, "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}
