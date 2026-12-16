package store

// migrations is the ordered list of panel schema versions. Each entry is
// applied exactly once; existing entries MUST NOT be edited once released.
var migrations = []string{
	// v1 — initial schema. Times are unix seconds.
	`
CREATE TABLE meta (
    key   TEXT    PRIMARY KEY,
    value INTEGER NOT NULL
);
INSERT INTO meta(key, value) VALUES ('revision', 0);

CREATE TABLE users (
    id             TEXT    PRIMARY KEY,
    name           TEXT    NOT NULL UNIQUE,
    pubkey_b64     TEXT    NOT NULL UNIQUE,
    privkey_sealed BLOB    NOT NULL,
    created_at     INTEGER NOT NULL,
    expires_at     INTEGER,
    quota          INTEGER,                       -- bytes per month, NULL = unlimited
    used           INTEGER NOT NULL DEFAULT 0,    -- current month, all nodes
    last_seen      INTEGER,
    status         TEXT    NOT NULL,
    revision       INTEGER NOT NULL
);
CREATE INDEX idx_users_revision ON users(revision);

-- Deleted users, so nodes can drop them on an incremental sync.
CREATE TABLE tombstones (
    id       TEXT    PRIMARY KEY,
    revision INTEGER NOT NULL
);
CREATE INDEX idx_tombstones_revision ON tombstones(revision);

CREATE TABLE nodes (
    id          TEXT    PRIMARY KEY,
    name        TEXT    NOT NULL,
    created_at  INTEGER NOT NULL,
    secret_hash BLOB    NOT NULL,                 -- SHA-256 of the node secret
    last_poll   INTEGER,
    last_seq    INTEGER NOT NULL DEFAULT 0,
    info        TEXT,                             -- JSON panelsync.NodeInfo
    remote_addr TEXT    NOT NULL DEFAULT '',
    rate_bps    REAL    NOT NULL DEFAULT 0,
    used_month  INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE node_usage (
    node_id TEXT    NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    user_id TEXT    NOT NULL,
    month   TEXT    NOT NULL,                     -- YYYY-MM, UTC
    bytes   INTEGER NOT NULL,
    PRIMARY KEY (node_id, user_id, month)
);

CREATE TABLE join_tokens (
    secret_hash BLOB    PRIMARY KEY,              -- SHA-256 of the token secret
    name        TEXT    NOT NULL,
    created_at  INTEGER NOT NULL,
    expires_at  INTEGER NOT NULL,
    used_at     INTEGER,
    node_id     TEXT
);

CREATE TABLE admins (
    username      TEXT    PRIMARY KEY,
    password_hash BLOB    NOT NULL,               -- bcrypt
    created_at    INTEGER NOT NULL
);
`,
	// v2 — month the usage counters belong to, as YYYYMM. 0 means unknown.
	`
INSERT INTO meta(key, value) VALUES ('period', 0);
`,
	// v3 — a stable ID per join token, so the API can list, re-issue and
	// delete one that no node has redeemed yet. IDs start with "join-".
	`
ALTER TABLE join_tokens ADD COLUMN id TEXT;
UPDATE join_tokens SET id = 'join-' || lower(hex(randomblob(16)));
CREATE UNIQUE INDEX idx_join_tokens_id ON join_tokens(id);
`,
	// v4 — groups of nodes, per-user device limits and the devices seen.
	// A node is in one group, a user in any number. Everything existing
	// goes into a "Default" group, which is also the group new users get.
	// With nodes joined, every user moves to a new revision and every node
	// owes a full snapshot, so a node upgraded before the panel, which
	// synced from it without groups, limits or devices, gets them.
	`
CREATE TABLE groups (
    id         TEXT    PRIMARY KEY,
    name       TEXT    NOT NULL UNIQUE,
    created_at INTEGER NOT NULL
);
CREATE TABLE user_groups (
    user_id  TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id TEXT NOT NULL REFERENCES groups(id),
    PRIMARY KEY (user_id, group_id)
);
ALTER TABLE nodes ADD COLUMN group_id TEXT REFERENCES groups(id);
ALTER TABLE nodes ADD COLUMN full_sync_rev INTEGER;          -- NULL = in sync, 0 = full snapshot owed, N = answered at revision N
ALTER TABLE join_tokens ADD COLUMN group_id TEXT;
ALTER TABLE users ADD COLUMN device_limit INTEGER;           -- NULL = panel default, 0 = unlimited
CREATE TABLE devices (
    user_id    TEXT    NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    id         TEXT    NOT NULL,
    name       TEXT    NOT NULL,
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL,
    last_node  TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (user_id, id)
);
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

INSERT INTO groups(id, name, created_at) VALUES ('grp-' || lower(hex(randomblob(16))), 'Default', unixepoch());
INSERT INTO user_groups(user_id, group_id) SELECT id, (SELECT id FROM groups) FROM users;
UPDATE nodes SET group_id = (SELECT id FROM groups);
UPDATE join_tokens SET group_id = (SELECT id FROM groups);
INSERT INTO settings(key, value) VALUES ('default_group', (SELECT id FROM groups)), ('default_device_limit', '3');
UPDATE meta SET value = value + 1 WHERE key = 'revision' AND EXISTS (SELECT 1 FROM nodes);
UPDATE users SET revision = (SELECT value FROM meta WHERE key = 'revision') WHERE EXISTS (SELECT 1 FROM nodes);
UPDATE nodes SET full_sync_rev = 0;
`,
	// v5 — a node in any number of groups. node_groups replaces
	// nodes.group_id, which stays NULL: SQLite cannot drop a column a
	// foreign key names. groups_rev is the revision of the node's last
	// change of groups, so a snapshot answered before it does not count.
	`
CREATE TABLE node_groups (
    node_id  TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    group_id TEXT NOT NULL REFERENCES groups(id),
    PRIMARY KEY (node_id, group_id)
);
INSERT INTO node_groups(node_id, group_id) SELECT id, group_id FROM nodes WHERE group_id IS NOT NULL;
UPDATE nodes SET group_id = NULL;
ALTER TABLE nodes ADD COLUMN groups_rev INTEGER NOT NULL DEFAULT 0;
`,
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
	// v9 — usage history. usage_hourly holds the bytes of each user
	// (scope 'u') and node (scope 'n') per UTC hour, written by the poll
	// that carries them; maintenance sums finished days into usage_daily
	// and moves the meta watermark usage_rolled_day (the first day not yet
	// summed, unix seconds). rate_samples keeps a throughput sample per
	// minute for the fleet (node_id '') and each node. bytes_total is every
	// byte the panel ever recorded, the Prometheus counter, seeded from the
	// monthly per-node usage kept so far.
	`
CREATE TABLE usage_hourly (
    scope TEXT    NOT NULL,                       -- 'u' user, 'n' node
    id    TEXT    NOT NULL,
    hour  INTEGER NOT NULL,                       -- start of the UTC hour
    bytes INTEGER NOT NULL,
    PRIMARY KEY (scope, id, hour)
) WITHOUT ROWID;
CREATE INDEX idx_usage_hourly_hour ON usage_hourly(hour);
CREATE TABLE usage_daily (
    scope TEXT    NOT NULL,
    id    TEXT    NOT NULL,
    day   INTEGER NOT NULL,                       -- start of the UTC day
    bytes INTEGER NOT NULL,
    PRIMARY KEY (scope, id, day)
) WITHOUT ROWID;
CREATE INDEX idx_usage_daily_day ON usage_daily(day);
CREATE TABLE rate_samples (
    node_id TEXT    NOT NULL,                     -- '' = the whole fleet
    at      INTEGER NOT NULL,                     -- start of the minute
    bps     REAL    NOT NULL,
    PRIMARY KEY (node_id, at)
) WITHOUT ROWID;
INSERT INTO meta(key, value) VALUES ('usage_rolled_day', 0),
    ('bytes_total', (SELECT COALESCE(SUM(bytes), 0) FROM node_usage));
INSERT INTO settings(key, value) VALUES ('usage_hourly_retention_days', '30'), ('usage_daily_retention_days', '400');
`,
	// v10 — notifications. notify_channels are webhook endpoints and
	// Telegram bots; secret_sealed is the webhook's HMAC secret or the bot
	// token, sealed with the panel secret. notify_events is the outbox of
	// events, notify_deliveries one row per event and destination (a
	// webhook, or one Telegram chat) with its retry state, notify_attempts
	// the recent delivery log per channel. notify_marks remembers which
	// once-only conditions (an expiry warning, a node gone offline) have
	// been announced. The meta watermark notify_audit_id is the last audit
	// entry turned into events; it starts at the newest entry so an upgrade
	// announces nothing that happened before it.
	`
CREATE TABLE notify_channels (
    id            TEXT    PRIMARY KEY,
    kind          TEXT    NOT NULL,               -- 'webhook' or 'telegram'
    name          TEXT    NOT NULL,
    url           TEXT    NOT NULL DEFAULT '',    -- webhook destination
    chat_ids      TEXT    NOT NULL DEFAULT '[]',  -- JSON array, Telegram
    secret_sealed BLOB    NOT NULL,
    allow_private INTEGER NOT NULL DEFAULT 0,
    events        TEXT    NOT NULL DEFAULT '[]',  -- JSON array; empty = every event
    enabled       INTEGER NOT NULL DEFAULT 1,
    created_at    INTEGER NOT NULL
);
CREATE TABLE notify_events (
    id         TEXT    PRIMARY KEY,
    type       TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    payload    TEXT    NOT NULL                   -- the JSON body delivered
);
CREATE INDEX idx_notify_events_created ON notify_events(created_at);
CREATE TABLE notify_deliveries (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id    TEXT    NOT NULL REFERENCES notify_events(id) ON DELETE CASCADE,
    channel_id  TEXT    NOT NULL REFERENCES notify_channels(id) ON DELETE CASCADE,
    target      TEXT    NOT NULL DEFAULT '',      -- the Telegram chat
    attempts    INTEGER NOT NULL DEFAULT 0,
    next_at     INTEGER,                          -- NULL once delivered or given up
    state       TEXT    NOT NULL DEFAULT 'pending'
);
CREATE INDEX idx_notify_deliveries_due ON notify_deliveries(next_at) WHERE next_at IS NOT NULL;
CREATE INDEX idx_notify_deliveries_event ON notify_deliveries(event_id);
CREATE TABLE notify_attempts (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    channel_id  TEXT    NOT NULL REFERENCES notify_channels(id) ON DELETE CASCADE,
    event_id    TEXT    NOT NULL,
    event_type  TEXT    NOT NULL,
    target      TEXT    NOT NULL DEFAULT '',
    at          INTEGER NOT NULL,
    status_code INTEGER NOT NULL DEFAULT 0,
    error       TEXT    NOT NULL DEFAULT '',
    duration_ms INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_notify_attempts_channel ON notify_attempts(channel_id, id);
CREATE TABLE notify_marks (
    kind    TEXT    NOT NULL,
    subject TEXT    NOT NULL,
    mark    TEXT    NOT NULL,
    at      INTEGER NOT NULL,
    PRIMARY KEY (kind, subject, mark)
) WITHOUT ROWID;
INSERT INTO meta(key, value) VALUES ('notify_audit_id', (SELECT COALESCE(MAX(id), 0) FROM audit_log));
INSERT INTO settings(key, value) VALUES ('notify_expiry_days', '3'), ('notify_quota_percent', '80'),
    ('notify_offline_minutes', '5');
`,
}
