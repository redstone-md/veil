// Package pgtest gives tests a private PostgreSQL schema when
// VEIL_TEST_POSTGRES_URL names a server, so store tests can run against
// PostgreSQL as well as SQLite.
package pgtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver
)

// EnvURL is the variable naming the test server, e.g.
// postgres://veil:veil@localhost:5432/veil_test?sslmode=disable.
const EnvURL = "VEIL_TEST_POSTGRES_URL"

// Enabled reports whether a test server is configured.
func Enabled() bool { return os.Getenv(EnvURL) != "" }

// URL returns the URL of a fresh, empty schema on the test server, dropped
// when the test ends, or "" when no server is configured.
func URL(t testing.TB) string {
	t.Helper()
	base := os.Getenv(EnvURL)
	if base == "" {
		return ""
	}
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	schema := "t_" + hex.EncodeToString(b[:])
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	if _, err := admin.ExecContext(context.Background(), `CREATE SCHEMA `+schema); err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(context.Background(), `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

// DSN returns URL(t) or, when no server is configured, the path of a
// SQLite file named file in the test's temporary directory: the database a
// test that runs on either opens.
func DSN(t testing.TB, file string) string {
	t.Helper()
	if u := URL(t); u != "" {
		return u
	}
	return filepath.Join(t.TempDir(), file)
}
