package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// copyTables is every table of the panel schema, parents before the tables
// whose foreign keys name them. Copy refuses a source with a table missing
// here, so a new table cannot be left behind silently.
var copyTables = []string{
	"meta", "settings", "workspaces", "groups", "node_profiles", "admins", "admin_workspace_roles", "users", "tombstones",
	"user_groups", "devices", "nodes", "node_groups", "node_usage", "node_commands", "join_tokens",
	"admin_sessions", "admin_totp", "admin_recovery_codes", "admin_passkeys", "admin_identities",
	"auth_challenges", "api_tokens", "audit_log", "usage_hourly", "usage_daily", "rate_samples",
	"notify_channels", "notify_events", "notify_deliveries", "notify_attempts", "notify_marks",
}

// identityTables have an id column the database numbers.
var identityTables = []string{"audit_log", "notify_deliveries", "notify_attempts"}

// ErrTargetNotEmpty is returned by Copy when the target already holds
// admins, users or nodes.
var ErrTargetNotEmpty = errors.New("panel store: the target database already holds admins, users or nodes")

// TableCount is how many rows Copy moved for one table.
type TableCount struct {
	Table string
	Rows  int64
}

// copyBatch is how many rows go into one INSERT.
const copyBatch = 200

// Copy copies every row of src into dst, which must be at the same schema
// and hold no admins, users or nodes (see Empty); what its migrations
// seeded (the Default group, settings, counters) is replaced by src's.
// Sealed keys and hashes are copied as they are, so the target needs the
// same panel secret. The source is read in one transaction and the target
// written in another, which commits only when every table's row count
// matches the source.
func Copy(ctx context.Context, src, dst *Store) ([]TableCount, error) {
	return copyAll(ctx, src, dst, false)
}

// Replace copies src into dst as Copy does, but replaces whatever dst
// holds. A failure leaves dst as it was.
func Replace(ctx context.Context, src, dst *Store) ([]TableCount, error) {
	return copyAll(ctx, src, dst, true)
}

// Empty reports whether the store holds no admins, users or nodes: no
// panel anyone has set up, so Copy may write into it.
func (s *Store) Empty(ctx context.Context) (bool, error) { return isEmpty(ctx, s.db) }

func isEmpty(ctx context.Context, q execer) (bool, error) {
	var used bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM admins) OR EXISTS (SELECT 1 FROM users)
    OR EXISTS (SELECT 1 FROM nodes)`).Scan(&used); err != nil {
		return false, fmt.Errorf("panel store: check target: %w", err)
	}
	return !used, nil
}

// copyAll is Copy, or with replace Replace.
func copyAll(ctx context.Context, src, dst *Store, replace bool) ([]TableCount, error) {
	have, err := src.tables(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range have {
		if !slices.Contains(copyTables, t) {
			return nil, fmt.Errorf("panel store: copy does not know table %s", t)
		}
	}
	rtx, err := src.db.raw.BeginTx(ctx, src.db.d.readTxOptions)
	if err != nil {
		return nil, fmt.Errorf("panel store: begin source: %w", err)
	}
	defer func() { _ = rtx.Rollback() }()
	read := copyEnd{tx: &sqlTx{raw: rtx, d: src.db.d}, store: src}
	var counts []TableCount
	err = dst.inTx(ctx, func(tx *sqlTx) error {
		counts = nil
		if !replace {
			empty, err := isEmpty(ctx, tx)
			if err != nil {
				return err
			}
			if !empty {
				return ErrTargetNotEmpty
			}
		}
		for _, t := range slices.Backward(copyTables) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+t); err != nil {
				return fmt.Errorf("panel store: clear %s: %w", t, err)
			}
		}
		for _, t := range copyTables {
			n, err := copyTable(ctx, read, copyEnd{tx: tx, store: dst}, t)
			if err != nil {
				return err
			}
			counts = append(counts, TableCount{Table: t, Rows: n})
		}
		for _, t := range identityTables {
			if err := dst.db.d.moveIdentity(ctx, tx, t); err != nil {
				return fmt.Errorf("panel store: move %s ids: %w", t, err)
			}
		}
		return nil
	})
	return counts, err
}

// copyEnd is one side of Copy: the transaction it reads or writes in and
// the store that transaction belongs to.
type copyEnd struct {
	tx    *sqlTx
	store *Store
}

// copyTable copies one table's rows in batches and checks the target ends
// with as many rows as the source has. Only the columns both databases
// have are copied: a SQLite panel keeps columns it can no longer drop
// (nodes.group_id), which PostgreSQL never had.
func copyTable(ctx context.Context, from, to copyEnd, table string) (int64, error) {
	all, err := to.store.columns(ctx, to.tx, table)
	if err != nil {
		return 0, err
	}
	have, err := from.store.columns(ctx, from.tx, table)
	if err != nil {
		return 0, err
	}
	var (
		cols  []column
		names []string
	)
	for _, c := range all {
		if slices.ContainsFunc(have, func(h column) bool { return h.name == c.name }) {
			cols, names = append(cols, c), append(names, c.name)
		}
	}
	rows, err := from.tx.QueryContext(ctx, `SELECT `+strings.Join(names, ", ")+` FROM `+table)
	if err != nil {
		return 0, fmt.Errorf("panel store: read %s: %w", table, err)
	}
	defer rows.Close()
	row := "(" + strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ") + ")"
	insert := `INSERT INTO ` + table + `(` + strings.Join(names, ", ") + `) VALUES `
	var (
		batch []any
		n     int64
	)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		k := len(batch) / len(cols)
		q := insert + strings.TrimSuffix(strings.Repeat(row+", ", k), ", ")
		if _, err := to.tx.ExecContext(ctx, q, batch...); err != nil {
			return fmt.Errorf("panel store: write %s: %w", table, err)
		}
		batch = batch[:0]
		return nil
	}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return 0, fmt.Errorf("panel store: read %s: %w", table, err)
		}
		for i, c := range cols {
			batch = append(batch, c.adapt(vals[i]))
		}
		if n++; n%copyBatch == 0 {
			if err := flush(); err != nil {
				return 0, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("panel store: read %s: %w", table, err)
	}
	if err := flush(); err != nil {
		return 0, err
	}
	var got int64
	if err := to.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&got); err != nil {
		return 0, fmt.Errorf("panel store: count %s: %w", table, err)
	}
	if got != n {
		return 0, fmt.Errorf("panel store: %s has %d rows in the target, %d in the source", table, got, n)
	}
	return n, nil
}

// column is a table column as either database declares it. class is the
// kind of value it holds, the same in both for a column that matches:
// "int64", "float", "text" or "bytes", or the declared type itself when it
// is none of those (such as PostgreSQL's 32-bit "integer"). def is its
// default as the database prints it, "" for none.
type column struct {
	name, class string
	notNull     bool
	def         string
}

// typeClasses maps the column types of both schemas to their class.
var typeClasses = map[string]string{
	"INTEGER": "int64", "bigint": "int64",
	"REAL": "float", "double precision": "float",
	"TEXT": "text", "text": "text",
	"BLOB": "bytes", "bytea": "bytes",
}

// adapt gives a source value the Go type the target column takes: SQLite
// may hand back text for a BLOB column and bytes for a TEXT one.
func (c column) adapt(v any) any {
	switch x := v.(type) {
	case string:
		if c.class == "bytes" {
			return []byte(x)
		}
	case []byte:
		if c.class != "bytes" {
			return string(x)
		}
	}
	return v
}

// columns lists a table's columns in schema order, read through q. A
// SQLite primary key column counts as NOT NULL, as PostgreSQL makes it.
func (s *Store) columns(ctx context.Context, q execer, table string) ([]column, error) {
	rows, err := q.QueryContext(ctx, s.db.d.columnsSQL, table)
	if err != nil {
		return nil, fmt.Errorf("panel store: columns of %s: %w", table, err)
	}
	defer rows.Close()
	var out []column
	for rows.Next() {
		var (
			c   column
			typ string
		)
		if err := rows.Scan(&c.name, &typ, &c.notNull, &c.def); err != nil {
			return nil, fmt.Errorf("panel store: columns of %s: %w", table, err)
		}
		c.class = typ
		if class, ok := typeClasses[typ]; ok {
			c.class = class
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// tables lists the store's tables other than the migrations bookkeeping.
func (s *Store) tables(ctx context.Context) ([]string, error) {
	var out []string
	rows, err := s.db.QueryContext(ctx, s.db.d.tablesSQL)
	if err != nil {
		return nil, fmt.Errorf("panel store: list tables: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("panel store: list tables: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
