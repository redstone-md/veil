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
// SQLite-only nodes.group_id, NULL since v5, is left out.
var pgMigrations = slices.Concat(pgMigrationsV1, pgMigrationsV2toV5)

// pgMigrationsV1 is the whole schema as SQLite has it at v12.
var pgMigrationsV1 = []string{
	// v1 — the schema of SQLite v12.
	`
CREATE TABLE meta (
    key   TEXT   PRIMARY KEY,
    value BIGINT NOT NULL
);
INSERT INTO meta(key, value) VALUES ('revision', 0), ('period', 0), ('usage_rolled_day', 0),
    ('bytes_total', 0), ('notify_audit_id', 0);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE groups (
    id         TEXT   PRIMARY KEY,
    name       TEXT   NOT NULL UNIQUE,
    created_at BIGINT NOT NULL
);
INSERT INTO groups(id, name, created_at)
    VALUES ('grp-' || replace(gen_random_uuid()::text, '-', ''), 'Default', extract(epoch FROM now())::bigint);
INSERT INTO settings(key, value) VALUES
    ('default_group', (SELECT id FROM groups)), ('default_device_limit', '3'),
    ('default_reset_strategy', 'month'), ('audit_retention_days', '365'),
    ('usage_hourly_retention_days', '30'), ('usage_daily_retention_days', '400'),
    ('notify_expiry_days', '3'), ('notify_quota_percent', '80'), ('notify_offline_minutes', '5');

CREATE TABLE users (
    id             TEXT   PRIMARY KEY,
    name           TEXT   NOT NULL UNIQUE,
    pubkey_b64     TEXT   NOT NULL UNIQUE,
    privkey_sealed BYTEA  NOT NULL,
    created_at     BIGINT NOT NULL,
    expires_at     BIGINT,
    quota          BIGINT,
    used           BIGINT NOT NULL DEFAULT 0,
    last_seen      BIGINT,
    status         TEXT   NOT NULL,
    revision       BIGINT NOT NULL,
    device_limit   BIGINT,
    note           TEXT   NOT NULL DEFAULT '',
    tags           TEXT   NOT NULL DEFAULT '[]',
    reset_strategy TEXT   NOT NULL DEFAULT 'month',
    period_start   BIGINT NOT NULL DEFAULT 0,
    period_end     BIGINT,
    on_hold_days   BIGINT
);
CREATE INDEX idx_users_revision ON users(revision);
CREATE INDEX idx_users_period_end ON users(period_end) WHERE period_end IS NOT NULL;

CREATE TABLE tombstones (
    id       TEXT   PRIMARY KEY,
    revision BIGINT NOT NULL
);
CREATE INDEX idx_tombstones_revision ON tombstones(revision);

CREATE TABLE user_groups (
    user_id  TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id TEXT NOT NULL REFERENCES groups(id),
    PRIMARY KEY (user_id, group_id)
);

CREATE TABLE devices (
    user_id    TEXT   NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    id         TEXT   NOT NULL,
    name       TEXT   NOT NULL,
    first_seen BIGINT NOT NULL,
    last_seen  BIGINT NOT NULL,
    last_node  TEXT   NOT NULL DEFAULT '',
    PRIMARY KEY (user_id, id)
);

CREATE TABLE node_profiles (
    id         TEXT   PRIMARY KEY,
    name       TEXT   NOT NULL UNIQUE,
    settings   TEXT   NOT NULL,
    revision   BIGINT NOT NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL
);

CREATE TABLE nodes (
    id             TEXT             PRIMARY KEY,
    name           TEXT             NOT NULL,
    created_at     BIGINT           NOT NULL,
    secret_hash    BYTEA            NOT NULL,
    last_poll      BIGINT,
    last_seq       BIGINT           NOT NULL DEFAULT 0,
    info           TEXT,
    remote_addr    TEXT             NOT NULL DEFAULT '',
    rate_bps       DOUBLE PRECISION NOT NULL DEFAULT 0,
    used_month     BIGINT           NOT NULL DEFAULT 0,
    full_sync_rev  BIGINT,
    groups_rev     BIGINT           NOT NULL DEFAULT 0,
    profile_id     TEXT             REFERENCES node_profiles(id),
    profile_status TEXT
);

CREATE TABLE node_groups (
    node_id  TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    group_id TEXT NOT NULL REFERENCES groups(id),
    PRIMARY KEY (node_id, group_id)
);

CREATE TABLE node_usage (
    node_id TEXT   NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    user_id TEXT   NOT NULL,
    month   TEXT   NOT NULL,
    bytes   BIGINT NOT NULL,
    PRIMARY KEY (node_id, user_id, month)
);

CREATE TABLE node_commands (
    id           TEXT   PRIMARY KEY,
    node_id      TEXT   NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    kind         TEXT   NOT NULL,
    lines        BIGINT NOT NULL DEFAULT 0,
    status       TEXT   NOT NULL,
    created_by   TEXT   NOT NULL DEFAULT '',
    created_at   BIGINT NOT NULL,
    delivered_at BIGINT,
    finished_at  BIGINT,
    output       TEXT   NOT NULL DEFAULT '',
    error        TEXT   NOT NULL DEFAULT ''
);
CREATE INDEX idx_node_commands_node ON node_commands(node_id, created_at);
CREATE UNIQUE INDEX idx_node_commands_in_flight ON node_commands(node_id, kind)
    WHERE status IN ('queued', 'delivered');

CREATE TABLE join_tokens (
    secret_hash BYTEA  PRIMARY KEY,
    name        TEXT   NOT NULL,
    created_at  BIGINT NOT NULL,
    expires_at  BIGINT NOT NULL,
    used_at     BIGINT,
    node_id     TEXT,
    id          TEXT,
    group_id    TEXT
);
CREATE UNIQUE INDEX idx_join_tokens_id ON join_tokens(id);

CREATE TABLE admins (
    username      TEXT   PRIMARY KEY,
    password_hash BYTEA  NOT NULL,
    created_at    BIGINT NOT NULL,
    role          TEXT   NOT NULL DEFAULT 'owner',
    disabled      BIGINT NOT NULL DEFAULT 0,
    last_login    BIGINT
);

CREATE TABLE admin_sessions (
    token_hash BYTEA  PRIMARY KEY,
    admin      TEXT   NOT NULL REFERENCES admins(username) ON DELETE CASCADE,
    role       TEXT   NOT NULL,
    expires_at BIGINT NOT NULL
);
CREATE INDEX idx_admin_sessions_admin ON admin_sessions(admin);
CREATE INDEX idx_admin_sessions_expires ON admin_sessions(expires_at);

CREATE TABLE api_tokens (
    id           TEXT   PRIMARY KEY,
    secret_hash  BYTEA  NOT NULL,
    name         TEXT   NOT NULL,
    scopes       TEXT   NOT NULL,
    created_by   TEXT   NOT NULL REFERENCES admins(username) ON DELETE CASCADE,
    created_at   BIGINT NOT NULL,
    expires_at   BIGINT,
    last_used_at BIGINT,
    last_used_ip TEXT   NOT NULL DEFAULT ''
);

CREATE TABLE audit_log (
    id           BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
    at           BIGINT NOT NULL,
    actor        TEXT   NOT NULL,
    token_id     TEXT   NOT NULL DEFAULT '',
    token_name   TEXT   NOT NULL DEFAULT '',
    ip           TEXT   NOT NULL DEFAULT '',
    action       TEXT   NOT NULL,
    target_type  TEXT   NOT NULL DEFAULT '',
    target_id    TEXT   NOT NULL DEFAULT '',
    target_label TEXT   NOT NULL DEFAULT '',
    detail       TEXT   NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_audit_at ON audit_log(at);
CREATE INDEX idx_audit_actor ON audit_log(actor, id);
CREATE INDEX idx_audit_target ON audit_log(target_id, id);

CREATE TABLE usage_hourly (
    scope TEXT   NOT NULL,
    id    TEXT   NOT NULL,
    hour  BIGINT NOT NULL,
    bytes BIGINT NOT NULL,
    PRIMARY KEY (scope, id, hour)
);
CREATE INDEX idx_usage_hourly_hour ON usage_hourly(hour);
CREATE TABLE usage_daily (
    scope TEXT   NOT NULL,
    id    TEXT   NOT NULL,
    day   BIGINT NOT NULL,
    bytes BIGINT NOT NULL,
    PRIMARY KEY (scope, id, day)
);
CREATE INDEX idx_usage_daily_day ON usage_daily(day);
CREATE TABLE rate_samples (
    node_id TEXT             NOT NULL,
    at      BIGINT           NOT NULL,
    bps     DOUBLE PRECISION NOT NULL,
    PRIMARY KEY (node_id, at)
);

CREATE TABLE notify_channels (
    id            TEXT   PRIMARY KEY,
    kind          TEXT   NOT NULL,
    name          TEXT   NOT NULL,
    url           TEXT   NOT NULL DEFAULT '',
    chat_ids      TEXT   NOT NULL DEFAULT '[]',
    secret_sealed BYTEA  NOT NULL,
    allow_private BIGINT NOT NULL DEFAULT 0,
    events        TEXT   NOT NULL DEFAULT '[]',
    enabled       BIGINT NOT NULL DEFAULT 1,
    created_at    BIGINT NOT NULL
);
CREATE TABLE notify_events (
    id         TEXT   PRIMARY KEY,
    type       TEXT   NOT NULL,
    created_at BIGINT NOT NULL,
    payload    TEXT   NOT NULL
);
CREATE INDEX idx_notify_events_created ON notify_events(created_at);
CREATE TABLE notify_deliveries (
    id         BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
    event_id   TEXT   NOT NULL REFERENCES notify_events(id) ON DELETE CASCADE,
    channel_id TEXT   NOT NULL REFERENCES notify_channels(id) ON DELETE CASCADE,
    target     TEXT   NOT NULL DEFAULT '',
    attempts   BIGINT NOT NULL DEFAULT 0,
    next_at    BIGINT,
    state      TEXT   NOT NULL DEFAULT 'pending'
);
CREATE INDEX idx_notify_deliveries_due ON notify_deliveries(next_at) WHERE next_at IS NOT NULL;
CREATE INDEX idx_notify_deliveries_event ON notify_deliveries(event_id);
CREATE TABLE notify_attempts (
    id          BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
    channel_id  TEXT   NOT NULL REFERENCES notify_channels(id) ON DELETE CASCADE,
    event_id    TEXT   NOT NULL,
    event_type  TEXT   NOT NULL,
    target      TEXT   NOT NULL DEFAULT '',
    at          BIGINT NOT NULL,
    status_code BIGINT NOT NULL DEFAULT 0,
    error       TEXT   NOT NULL DEFAULT '',
    duration_ms BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX idx_notify_attempts_channel ON notify_attempts(channel_id, id);
CREATE TABLE notify_marks (
    kind    TEXT   NOT NULL,
    subject TEXT   NOT NULL,
    mark    TEXT   NOT NULL,
    at      BIGINT NOT NULL,
    PRIMARY KEY (kind, subject, mark)
);
`,
}
