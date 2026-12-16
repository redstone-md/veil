package store

// migrationsV9toV10 add usage history and notifications.
var migrationsV9toV10 = []string{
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
