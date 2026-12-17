package store

// migrationsV11toV15 add node profiles, node commands, stored admin
// sessions and workspaces.
var migrationsV11toV15 = []string{
	// v11 — node profiles and remote node commands. A profile holds the
	// node settings the panel manages (nodeprofile.Settings as JSON);
	// revision grows with every change of its settings. nodes.profile_id
	// assigns one, nodes.profile_status is the node's last report of what
	// it runs (panelsync.ProfileStatus as JSON). node_commands is the queue
	// and history of commands: queued, then delivered in a poll answer,
	// then ok, failed or unsupported by the node's report, or expired. At
	// most one command of a kind is in flight per node.
	`
CREATE TABLE node_profiles (
    id         TEXT    PRIMARY KEY,
    name       TEXT    NOT NULL UNIQUE,
    settings   TEXT    NOT NULL,
    revision   INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
ALTER TABLE nodes ADD COLUMN profile_id TEXT REFERENCES node_profiles(id);
ALTER TABLE nodes ADD COLUMN profile_status TEXT;
CREATE TABLE node_commands (
    id           TEXT    PRIMARY KEY,
    node_id      TEXT    NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    kind         TEXT    NOT NULL,
    lines        INTEGER NOT NULL DEFAULT 0,
    status       TEXT    NOT NULL,
    created_by   TEXT    NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    delivered_at INTEGER,
    finished_at  INTEGER,
    output       TEXT    NOT NULL DEFAULT '',
    error        TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX idx_node_commands_node ON node_commands(node_id, created_at);
CREATE UNIQUE INDEX idx_node_commands_in_flight ON node_commands(node_id, kind)
    WHERE status IN ('queued', 'delivered');
`,
	// v12 — admin sessions in the database instead of panel memory, so
	// every panel replica sharing a PostgreSQL database accepts a session
	// any of them opened, and a restart signs nobody out. Only the SHA-256
	// of the cookie token is stored. The role is fixed for the session's
	// life.
	`
CREATE TABLE admin_sessions (
    token_hash BLOB    PRIMARY KEY,
    admin      TEXT    NOT NULL REFERENCES admins(username) ON DELETE CASCADE,
    role       TEXT    NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX idx_admin_sessions_admin ON admin_sessions(admin);
CREATE INDEX idx_admin_sessions_expires ON admin_sessions(expires_at);
`,
	// v13 — workspaces (ADR-0009). A built-in "default" workspace owns
	// every existing user and group. Users and groups belong to exactly one
	// workspace; the store checks the reference, since SQLite cannot add a
	// REFERENCES column with a non-NULL default. Quotas are NULL when unset.
	// An admin either has a panel-wide role or, with role '', the
	// workspace roles in admin_workspace_roles. Audit entries and
	// notification events carry the workspace they concern (NULL for the
	// panel), and a channel with a workspace takes only that workspace's
	// events. Usage history gains the 'w' scope, a workspace's bytes.
	`
CREATE TABLE workspaces (
    id                TEXT    PRIMARY KEY,
    name              TEXT    NOT NULL UNIQUE,
    created_at        INTEGER NOT NULL,
    max_users         INTEGER,
    max_traffic_bytes INTEGER,
    max_device_limit  INTEGER,
    max_groups        INTEGER
);
INSERT INTO workspaces(id, name, created_at) VALUES ('default', 'Default', unixepoch());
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
