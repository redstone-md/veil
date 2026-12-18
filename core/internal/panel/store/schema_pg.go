package store

import "slices"

// pgMigrations is the ordered list of PostgreSQL schema versions. Its
// numbering is independent of the SQLite list: v1 is the whole schema as
// SQLite has it at v12, so a fresh PostgreSQL database starts there. A
// later schema change is appended to both lists, each in its own dialect;
// TestPostgresSchemaMatchesSQLite keeps them in step. Existing entries MUST
// NOT be edited once released.
//
// The types follow the SQLite schema: times are unix seconds in BIGINT,
// flags are 0/1 BIGINT, secrets and sealed keys BYTEA, JSON is TEXT. The
// SQLite-only nodes.group_id, NULL since v5, is left out. As in SQLite,
// each file of versions (schema_pg_v*.go) is named by the ones it holds.
var pgMigrations = slices.Concat(pgMigrationsV1, pgMigrationsV2toV6)
