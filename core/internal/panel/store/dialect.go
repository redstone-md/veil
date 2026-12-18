package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/redstone-md/veil/core/internal/pgdb"
)

// dialect is what differs between the SQLite and PostgreSQL drivers once
// the store's SQL is written portably: placeholders, argument types, how a
// unique violation reads, how transactions are isolated, the catalog
// queries, how the whole database is copied and backed up, and whether
// replicas share it. The advisory locks of the leader election and the
// audit fence are PostgreSQL's alone and stay with the code that takes
// them.
type dialect struct {
	// name is the driver, "sqlite" or "postgres", as a backup records its
	// source (see Store.Driver).
	name string
	// txOptions start every write transaction. SQLite takes the write lock
	// at BEGIN (_txlock=immediate in the DSN), so nil is enough; PostgreSQL
	// runs them SERIALIZABLE and retries a serialization failure.
	txOptions *sql.TxOptions
	// readTxOptions start the transaction Copy reads a source in. A
	// PostgreSQL source may be live (a backup), so every table is read in
	// one snapshot; a SQLite read transaction is one already.
	readTxOptions *sql.TxOptions
	// tablesSQL lists the tables other than the migrations bookkeeping.
	// columnsSQL lists the columns of the table it is given, in schema
	// order: name, type, whether NOT NULL (a SQLite primary key counts, as
	// PostgreSQL makes it) and the default as printed, "" for none.
	tablesSQL, columnsSQL string
	// vacuumInto: Snapshot copies the database with VACUUM INTO. Without
	// it the rows are copied into a new SQLite file (see Copy).
	vacuumInto bool
	// shared: several panel replicas may share the database, so one of
	// them leads the background work (see Store.Lead).
	shared bool
	// scheduledBackups: the panel takes scheduled snapshots of the
	// database (see Store.ScheduledBackups). PostgreSQL is backed up with
	// its own tools instead.
	scheduledBackups bool
	// uniques resolves a PostgreSQL unique violation's constraint name to
	// "table.column" (see pgdb.UniqueKeys); each PostgreSQL store reads it
	// from its own schema when it opens.
	uniques map[string]string
}

var (
	sqliteDialect = &dialect{
		name:             "sqlite",
		tablesSQL:        `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT IN ('migrations', 'sqlite_sequence')`,
		columnsSQL:       `SELECT name, upper(type), "notnull" = 1 OR pk > 0, COALESCE(dflt_value, '') FROM pragma_table_info(?)`,
		vacuumInto:       true,
		scheduledBackups: true,
	}
	postgresDialect = &dialect{
		name:          "postgres",
		txOptions:     &sql.TxOptions{Isolation: sql.LevelSerializable},
		readTxOptions: &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true},
		tablesSQL: `SELECT table_name FROM information_schema.tables
WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' AND table_name <> 'migrations'`,
		columnsSQL: `SELECT column_name, data_type, is_nullable = 'NO', COALESCE(column_default, '') FROM information_schema.columns
WHERE table_schema = current_schema() AND table_name = ? ORDER BY ordinal_position`,
		shared: true,
	}
)

// postgres reports whether d speaks to PostgreSQL. It decides the parts of
// the dialect that are code rather than settings: placeholders, argument
// types, unique violations, retries and identity sequences.
func (d *dialect) postgres() bool { return d.name == postgresDialect.name }

// rebind returns query with "?" placeholders numbered for PostgreSQL. A "?"
// inside a quoted string, a quoted identifier or a line comment is kept.
func (d *dialect) rebind(query string) string {
	if !d.postgres() || !strings.Contains(query, "?") {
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
	if !d.postgres() {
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
	if d.postgres() {
		name, ok := pgdb.UniqueConstraint(err)
		return ok && (column == "" || d.uniques[name] == column)
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") && strings.Contains(msg, column)
}

// retryable reports whether a failed transaction may succeed when run
// again: a PostgreSQL serialization failure or deadlock.
func (d *dialect) retryable(err error) bool {
	if !d.postgres() {
		return false
	}
	switch pgdb.SQLState(err) {
	case "40001", "40P01":
		return true
	}
	return false
}

// moveIdentity moves the id sequence of table, one of identityTables, past
// the ids Copy wrote into it. SQLite's AUTOINCREMENT follows them itself.
func (d *dialect) moveIdentity(ctx context.Context, tx *sqlTx, table string) error {
	if !d.postgres() {
		return nil
	}
	_, err := tx.ExecContext(ctx, `SELECT setval(pg_get_serial_sequence('`+table+`', 'id'),
    COALESCE((SELECT MAX(id) FROM `+table+`), 0) + 1, false)`)
	return err
}
