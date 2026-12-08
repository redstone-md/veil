// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package users

// migrations is the ordered list of schema versions. Each entry is
// applied exactly once, in order, the first time the corresponding
// version is missing from the migrations table.
//
// Existing migrations MUST NOT be edited once released; add new
// migrations to the end.
var migrations = []string{
	// v1 — initial schema.
	`
CREATE TABLE IF NOT EXISTS users (
    id                          TEXT    PRIMARY KEY,                        -- UUIDv7
    name                        TEXT    NOT NULL UNIQUE,
    pubkey_b64                  TEXT    NOT NULL UNIQUE,                    -- base64 Noise XK static public
    created_at                  INTEGER NOT NULL,                            -- unix seconds
    expires_at                  INTEGER,                                     -- nullable
    quota_bytes_per_month       INTEGER,                                     -- nullable = unlimited
    used_bytes_current_month    INTEGER NOT NULL DEFAULT 0,
    quota_period_start          INTEGER NOT NULL,                            -- unix seconds
    last_seen                   INTEGER,
    status                      TEXT    NOT NULL DEFAULT 'active',           -- active|revoked|expired|quota_exceeded
    notes                       TEXT,
    tags                        TEXT                                         -- JSON array of strings
);
CREATE INDEX IF NOT EXISTS idx_users_pubkey ON users(pubkey_b64);
CREATE INDEX IF NOT EXISTS idx_users_status ON users(status);

CREATE TABLE IF NOT EXISTS admin_users (
    username        TEXT    PRIMARY KEY,
    password_hash   BLOB    NOT NULL,                                       -- bcrypt
    created_at      INTEGER NOT NULL
);
`,
	// v2 — panel replica: usage counted here but not yet acknowledged by
	// the panel, plus the replica revision and outbox sequence counter.
	`
ALTER TABLE users ADD COLUMN unreported_bytes INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS usage_outbox (
    seq     INTEGER NOT NULL,
    user_id TEXT    NOT NULL,
    bytes   INTEGER NOT NULL,
    PRIMARY KEY (seq, user_id)
);

CREATE TABLE IF NOT EXISTS meta (
    key   TEXT    PRIMARY KEY,
    value INTEGER NOT NULL
);
INSERT OR IGNORE INTO meta(key, value) VALUES ('revision', 0), ('next_seq', 1);
`,
	// v3 — whether the store is a panel's replica, recorded on its own so
	// it survives the revision going back to 0 when the node joins again. A
	// store that has applied a panel revision already is one.
	`
INSERT OR IGNORE INTO meta(key, value)
SELECT 'replica', CASE WHEN value > 0 THEN 1 ELSE 0 END FROM meta WHERE key = 'revision';
`,
	// v4 — each replicated user's groups, effective device limit (0 =
	// unlimited) and accepted device IDs; the lists are JSON arrays. The
	// panel sends a user again only when the user changes, so the revision
	// goes back to 0 and the next poll fetches every user with these fields.
	`
ALTER TABLE users ADD COLUMN group_ids    TEXT    NOT NULL DEFAULT '[]';
ALTER TABLE users ADD COLUMN device_limit INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN device_ids   TEXT    NOT NULL DEFAULT '[]';
UPDATE meta SET value = 0 WHERE key = 'revision';
`,
}
