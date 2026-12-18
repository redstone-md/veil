package store

import (
	"context"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
)

// openStore opens an empty store: on PostgreSQL when VEIL_TEST_POSTGRES_URL
// is set, else on a SQLite file. It is storetest.Open for this package's
// own tests, which cannot import storetest: storetest imports the store.
func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(pgtest.DSN(t, "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func mustUser(t *testing.T, s *Store, name string, quota *int64) User {
	t.Helper()
	u, err := s.CreateUser(context.Background(), User{
		Name: name, PubkeyB64: "pk-" + name, PrivkeySealed: []byte("sealed-" + name), Quota: quota,
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func mustJoin(t *testing.T, s *Store) Node {
	t.Helper()
	ctx := context.Background()
	secret, err := s.CreateJoinToken(ctx, "n1", defaultGroup(t, s), time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	n, _, err := s.RedeemJoinToken(ctx, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// defaultGroup is the group new users and nodes join unless told otherwise.
func defaultGroup(t *testing.T, s *Store) string {
	t.Helper()
	d, err := s.GetDefaults(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return d.GroupID
}

func ids(us []User) []string {
	var out []string
	for _, u := range us {
		out = append(out, u.ID)
	}
	return out
}
