package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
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
	// A doubled quote inside a literal reads as two adjacent literals, so
	// the question mark between them stays text.
	if got := postgresDialect.rebind("SELECT 'a''?b', ?"); got != "SELECT 'a''?b', $1" {
		t.Fatalf("rebind of an escaped quote: got %q", got)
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
	got, err := s.GetUser(context.Background(), AllWorkspaces(), u.ID)
	if err != nil || got.Used != 2*rounds*100 {
		t.Fatalf("used %d (%v), want %d", got.Used, err, 2*rounds*100)
	}
}

// The PostgreSQL schema is the SQLite schema at its latest version: same
// tables and columns, each of the same type class, nullability and
// default, and the same seeded keys. A migration added to one list only,
// or written differently in each, fails here.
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
	a, b := schemaShape(t, lite), schemaShape(t, pg)
	for _, c := range a {
		if !slices.Contains(b, c) {
			t.Errorf("sqlite only:   %s", c)
		}
	}
	for _, c := range b {
		if !slices.Contains(a, c) {
			t.Errorf("postgres only: %s", c)
		}
	}
	for _, query := range []string{`SELECT key FROM meta`, `SELECT key FROM settings`} {
		if a, b := columnValues(t, lite, query), columnValues(t, pg, query); !slices.Equal(a, b) {
			t.Errorf("%s differs:\nsqlite   %v\npostgres %v", query, a, b)
		}
	}
}

// schemaShape describes each column of the store's tables as "table.column
// class null|not null default", sorted, leaving out SQLite's nodes.group_id,
// which PostgreSQL never had.
func schemaShape(t *testing.T, s *Store) []string {
	t.Helper()
	ctx := context.Background()
	tables, err := s.tables(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, table := range tables {
		cols, err := s.columns(ctx, s.db, table)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cols {
			if table+"."+c.name == "nodes.group_id" {
				continue
			}
			null := "null"
			if c.notNull {
				null = "not null"
			}
			out = append(out, fmt.Sprintf("%s.%s %s %s default %s", table, c.name, c.class, null, pgCast.ReplaceAllString(c.def, "")))
		}
	}
	slices.Sort(out)
	return out
}

// pgCast is the type cast PostgreSQL adds to a default, as in 'en'::text.
var pgCast = regexp.MustCompile(`::[a-z ]+$`)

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
