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
}
