package store

import "slices"

// migrations is the ordered list of panel schema versions. Each entry is
// applied exactly once; existing entries MUST NOT be edited once released.
// The versions live in one file per range (schema_v*.go); a new version is
// appended to the last range, or to a new range listed here.
var migrations = slices.Concat(
	migrationsV1toV5,
	migrationsV6toV8,
	migrationsV9toV10,
	migrationsV11toV15,
	migrationsV16toV20,
)
