package store

// migrationsV6toV8 add user metadata, admin roles, API tokens and the
// audit log.
var migrationsV6toV8 = []string{
	// v6 — the operator's notes and tags on a user, a traffic reset strategy
	// per user and the on-hold status. period_start/period_end bound the
	// user's current usage period for strategies other than the panel-wide
	// calendar month ("month") and a lifetime quota ("never"), which keep
	// period_end NULL. on_hold_days, when set, is the length of the expiry
	// that starts at the user's first connection.
	`
ALTER TABLE users ADD COLUMN note TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';           -- JSON array of strings
ALTER TABLE users ADD COLUMN reset_strategy TEXT NOT NULL DEFAULT 'month';
ALTER TABLE users ADD COLUMN period_start INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN period_end INTEGER;
ALTER TABLE users ADD COLUMN on_hold_days INTEGER;
UPDATE users SET period_start = created_at;
CREATE INDEX idx_users_period_end ON users(period_end) WHERE period_end IS NOT NULL;
INSERT INTO settings(key, value) VALUES ('default_reset_strategy', 'month');
`,
	// v7 — admin roles and API tokens. Every existing admin becomes an
	// owner, so an upgrade changes nobody's access. A token belongs to the
	// admin who made it and goes with them.
	`
ALTER TABLE admins ADD COLUMN role TEXT NOT NULL DEFAULT 'owner';
ALTER TABLE admins ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE admins ADD COLUMN last_login INTEGER;
CREATE TABLE api_tokens (
    id           TEXT    PRIMARY KEY,
    secret_hash  BLOB    NOT NULL,                -- SHA-256 of the token secret
    name         TEXT    NOT NULL,
    scopes       TEXT    NOT NULL,                -- JSON array of permissions
    created_by   TEXT    NOT NULL REFERENCES admins(username) ON DELETE CASCADE,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER,
    last_used_at INTEGER,
    last_used_ip TEXT    NOT NULL DEFAULT ''
);
`,
	// v8 — the audit log: who changed what, and failed sign-ins and
	// refused requests. Times are unix seconds; id orders entries within a
	// second and is the API's cursor. Entries older than
	// audit_retention_days are pruned by maintenance.
	`
CREATE TABLE audit_log (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    at           INTEGER NOT NULL,
    actor        TEXT    NOT NULL,                -- admin username, 'system', or '' for an unknown caller
    token_id     TEXT    NOT NULL DEFAULT '',
    token_name   TEXT    NOT NULL DEFAULT '',
    ip           TEXT    NOT NULL DEFAULT '',
    action       TEXT    NOT NULL,
    target_type  TEXT    NOT NULL DEFAULT '',
    target_id    TEXT    NOT NULL DEFAULT '',
    target_label TEXT    NOT NULL DEFAULT '',
    detail       TEXT    NOT NULL DEFAULT '{}'    -- JSON object
);
CREATE INDEX idx_audit_at ON audit_log(at);
CREATE INDEX idx_audit_actor ON audit_log(actor, id);
CREATE INDEX idx_audit_target ON audit_log(target_id, id);
INSERT INTO settings(key, value) VALUES ('audit_retention_days', '365');
`,
}
