package store

import "slices"

// migrations is the ordered list of panel schema versions. Each entry is
// applied exactly once; existing entries MUST NOT be edited once released.
// The versions live in files named by the range they hold (schema_vA_vB.go);
// a new version goes at the end of the last one, which is renamed to match,
// or into a new file listed here.
var migrations = slices.Concat(
	migrationsV1toV5,
	migrationsV6toV8,
	migrationsV9toV10,
	migrationsV11toV15,
	migrationsV16toV17,
)
