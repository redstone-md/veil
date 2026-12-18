package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/pgdb/pgtest"
)

func TestRebindNumbersPlaceholdersOutsideQuotes(t *testing.T) {
	got := postgresDialect.rebind("SELECT '?', \"a?\" FROM t -- why?\nWHERE a = ? AND b IN (?, ?)")
	want := "SELECT '?', \"a?\" FROM t -- why?\nWHERE a = $1 AND b IN ($2, $3)"
	if got != want {
		t.Fatalf("rebind:\n got %q\nwant %q", got, want)
	}
	if q := "SELECT ?"; sqliteDialect.rebind(q) != q {
		t.Fatal("SQLite placeholders must stay as they are")
	}
}

// A unique violation is matched by its constraint name, which PostgreSQL
// never translates, so a server with lc_messages in another language still
// reports duplicates as such.
func TestIsUniqueIgnoresServerLanguage(t *testing.T) {
	d := *postgresDialect
	d.uniques = map[string]string{"users_name_key": "users.name"}
	err := fmt.Errorf("insert: %w", &pgconn.PgError{Code: "23505", TableName: "users", ConstraintName: "users_name_key",
		Detail: `Ключ "(name)=(alice)" уже существует.`})
	if !d.isUnique(err, "users.name") || !d.isUnique(err, "") {
		t.Fatal("a localized unique violation on users.name was not recognised")
	}
	if d.isUnique(err, "users.pubkey_b64") {
		t.Fatal("the violation matched another column")
	}
}

// Two panels redeeming one join token at once create one node: the other
// sees the token used.
func TestRedeemJoinTokenConcurrentlyOnce(t *testing.T) {
	s := openStore(t)
	secret, err := s.CreateJoinToken(context.Background(), "edge", defaultGroup(t, s), time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, _, errs[i] = s.RedeemJoinToken(context.Background(), secret, time.Now()) })
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrTokenUsed):
			t.Fatalf("loser: %v, want ErrTokenUsed", err)
		}
	}
	nodes, err := s.ListNodes(context.Background())
	if err != nil || won != 1 || len(nodes) != 1 {
		t.Fatalf("winners %d, nodes %d (%v); want one of each", won, len(nodes), err)
	}
}

// Polls of two nodes for the same user at once both count: the
// read-modify-write of the user's usage must not lose either.
func TestConcurrentPollsCountEveryByte(t *testing.T) {
	s := openStore(t)
	u := mustUser(t, s, "alice", nil)
	nodes := []Node{mustJoin(t, s), mustJoin(t, s)}
	const rounds = 10
	var wg sync.WaitGroup
	for _, n := range nodes {
		wg.Go(func() {
			for seq := int64(1); seq <= rounds; seq++ {
				req := panelsync.PollRequest{Seq: seq, Usage: map[string]int64{u.ID: 100}}
				if _, err := s.RecordPoll(context.Background(), n.ID, req, "", time.Now()); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	got, err := s.GetUser(context.Background(), u.ID)
	if err != nil || got.Used != 2*rounds*100 {
		t.Fatalf("used %d (%v), want %d", got.Used, err, 2*rounds*100)
	}
}

// The PostgreSQL schema is the SQLite schema at its latest version: same
// tables, columns and seeded keys. A migration added to one list only fails
// here.
func TestPostgresSchemaMatchesSQLite(t *testing.T) {
	dsn := pgtest.URL(t)
	if dsn == "" {
		t.Skip(pgtest.EnvURL + " not set")
	}
	lite, err := Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer lite.Close()
	pg, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	queries := map[*Store][3]string{
		lite: {`SELECT m.name || '.' || c.name FROM sqlite_master m JOIN pragma_table_info(m.name) c
WHERE m.type = 'table' AND m.name NOT IN ('migrations', 'sqlite_sequence') AND m.name || '.' || c.name <> 'nodes.group_id'`,
			`SELECT key FROM meta`, `SELECT key FROM settings`},
		pg: {`SELECT table_name || '.' || column_name FROM information_schema.columns
WHERE table_schema = current_schema() AND table_name <> 'migrations'`, `SELECT key FROM meta`, `SELECT key FROM settings`},
	}
	for i, what := range []string{"columns", "meta keys", "settings keys"} {
		a, b := columnValues(t, lite, queries[lite][i]), columnValues(t, pg, queries[pg][i])
		if !slices.Equal(a, b) {
			t.Errorf("%s differ:\nsqlite   %v\npostgres %v", what, a, b)
		}
	}
}

// columnValues runs a one-column query and returns its values sorted.
func columnValues(t *testing.T, s *Store, query string) []string {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}
