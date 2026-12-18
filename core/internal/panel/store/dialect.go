package store

import (
	"database/sql"
	"strconv"
	"strings"

	"github.com/redstone-md/veil/core/internal/pgdb"
)

// dialect is what differs between the SQLite and PostgreSQL drivers once
// the store's SQL is written portably: placeholders, argument types, how a
// unique violation reads, and how write transactions are isolated.
type dialect struct {
	name string
	// numbered rewrites "?" placeholders as PostgreSQL's $1, $2, ...
	numbered bool
	// txOptions start every write transaction. SQLite takes the write lock
	// at BEGIN (_txlock=immediate in the DSN), so nil is enough; PostgreSQL
	// runs them SERIALIZABLE and retries a serialization failure.
	txOptions *sql.TxOptions
	// uniques resolves a PostgreSQL unique violation's constraint name to
	// "table.column" (see pgdb.UniqueKeys); each PostgreSQL store reads it
	// from its own schema when it opens.
	uniques map[string]string
}

var (
	sqliteDialect   = &dialect{name: "sqlite"}
	postgresDialect = &dialect{name: "postgres", numbered: true,
		txOptions: &sql.TxOptions{Isolation: sql.LevelSerializable}}
)

// postgres reports whether d speaks to PostgreSQL.
func (d *dialect) postgres() bool { return d.name == postgresDialect.name }

// rebind returns query with "?" placeholders numbered for PostgreSQL. A "?"
// inside a quoted string, a quoted identifier or a line comment is kept.
func (d *dialect) rebind(query string) string {
	if !d.numbered || !strings.Contains(query, "?") {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 16)
	n := 0
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch {
		case c == '\'' || c == '"':
			end := strings.IndexByte(query[i+1:], c)
			if end < 0 {
				b.WriteString(query[i:])
				return b.String()
			}
			b.WriteString(query[i : i+end+2])
			i += end + 1
		case c == '-' && i+1 < len(query) && query[i+1] == '-':
			end := strings.IndexByte(query[i:], '\n')
			if end < 0 {
				b.WriteString(query[i:])
				return b.String()
			}
			b.WriteString(query[i : i+end])
			i += end - 1
		case c == '?':
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// args adapts arguments to the driver. Flags are 0/1 integers in both
// schemas; SQLite stores a Go bool that way itself, pgx needs the integer.
func (d *dialect) args(args []any) []any {
	if !d.numbered {
		return args
	}
	out := args
	for i, a := range args {
		if v, ok := a.(bool); ok {
			if &out[0] == &args[0] {
				out = append([]any(nil), args...)
			}
			out[i] = int64(0)
			if v {
				out[i] = int64(1)
			}
		}
	}
	return out
}

// isUnique reports whether err is a unique violation on column, given as
// "table.column". An empty column matches any unique violation.
func (d *dialect) isUnique(err error, column string) bool {
	if err == nil {
		return false
	}
	if d.numbered {
		name, ok := pgdb.UniqueConstraint(err)
		return ok && (column == "" || d.uniques[name] == column)
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") && strings.Contains(msg, column)
}

// retryable reports whether a failed transaction may succeed when run
// again: a PostgreSQL serialization failure or deadlock.
func (d *dialect) retryable(err error) bool {
	if !d.numbered {
		return false
	}
	switch pgdb.SQLState(err) {
	case "40001", "40P01":
		return true
	}
	return false
}
