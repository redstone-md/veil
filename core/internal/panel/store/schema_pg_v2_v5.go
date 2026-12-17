package store

// pgMigrationsV2toV5 are the PostgreSQL versions after v1, each the
// counterpart of a SQLite version.
var pgMigrationsV2toV5 = []string{
	// v2 — workspaces, as SQLite v13.
	`
CREATE TABLE workspaces (
    id                TEXT   PRIMARY KEY,
    name              TEXT   NOT NULL UNIQUE,
    created_at        BIGINT NOT NULL,
    max_users         BIGINT,
    max_traffic_bytes BIGINT,
    max_device_limit  BIGINT,
    max_groups        BIGINT
);
INSERT INTO workspaces(id, name, created_at) VALUES ('default', 'Default', extract(epoch FROM now())::bigint);
ALTER TABLE users ADD COLUMN workspace_id TEXT NOT NULL DEFAULT 'default';
ALTER TABLE groups ADD COLUMN workspace_id TEXT NOT NULL DEFAULT 'default';
CREATE INDEX idx_users_workspace ON users(workspace_id);
CREATE INDEX idx_groups_workspace ON groups(workspace_id);
CREATE TABLE admin_workspace_roles (
    admin        TEXT NOT NULL REFERENCES admins(username) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    role         TEXT NOT NULL,
    PRIMARY KEY (admin, workspace_id)
);
ALTER TABLE audit_log ADD COLUMN workspace_id TEXT;
CREATE INDEX idx_audit_workspace ON audit_log(workspace_id, id);
ALTER TABLE notify_channels ADD COLUMN workspace_id TEXT REFERENCES workspaces(id) ON DELETE CASCADE;
ALTER TABLE notify_events ADD COLUMN workspace_id TEXT;
`,
	// v3 — node details, as SQLite v14.
	`
ALTER TABLE nodes ADD COLUMN country TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN region TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN traffic_cap_bytes BIGINT;
ALTER TABLE nodes ADD COLUMN traffic_alert_pct INTEGER;
ALTER TABLE nodes ADD COLUMN traffic_reset_day INTEGER NOT NULL DEFAULT 1;
ALTER TABLE nodes ADD COLUMN consumption_multiplier DOUBLE PRECISION NOT NULL DEFAULT 1;
ALTER TABLE nodes ADD COLUMN cap_used BIGINT NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN cap_period BIGINT NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN monthly_cost_cents BIGINT;
ALTER TABLE nodes ADD COLUMN currency TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN billing_day INTEGER;
ALTER TABLE nodes ADD COLUMN notes TEXT NOT NULL DEFAULT '';
`,
}
