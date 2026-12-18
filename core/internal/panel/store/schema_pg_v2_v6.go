package store

// pgMigrationsV2toV6 are the PostgreSQL versions after v1, each the
// counterpart of a SQLite version.
var pgMigrationsV2toV6 = []string{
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
ALTER TABLE nodes ADD COLUMN traffic_alert_pct BIGINT;
ALTER TABLE nodes ADD COLUMN traffic_reset_day BIGINT NOT NULL DEFAULT 1;
ALTER TABLE nodes ADD COLUMN consumption_multiplier DOUBLE PRECISION NOT NULL DEFAULT 1;
ALTER TABLE nodes ADD COLUMN cap_used BIGINT NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN cap_period BIGINT NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN monthly_cost_cents BIGINT;
ALTER TABLE nodes ADD COLUMN currency TEXT NOT NULL DEFAULT '';
ALTER TABLE nodes ADD COLUMN billing_day BIGINT;
ALTER TABLE nodes ADD COLUMN notes TEXT NOT NULL DEFAULT '';
`,
	// v4 — sign-in methods, as SQLite v15 (ADR-0010).
	`
ALTER TABLE admin_sessions ADD COLUMN stage TEXT NOT NULL DEFAULT '';
ALTER TABLE admin_sessions ADD COLUMN created_at BIGINT NOT NULL DEFAULT 0;
ALTER TABLE admins ADD COLUMN webauthn_handle BYTEA;
CREATE UNIQUE INDEX idx_admins_webauthn_handle ON admins(webauthn_handle);
CREATE TABLE admin_totp (
    admin         TEXT    PRIMARY KEY REFERENCES admins(username) ON DELETE CASCADE,
    secret_sealed BYTEA   NOT NULL,
    enabled       BIGINT  NOT NULL DEFAULT 0,
    last_step     BIGINT  NOT NULL DEFAULT 0,
    created_at    BIGINT  NOT NULL
);
CREATE TABLE admin_recovery_codes (
    admin     TEXT    NOT NULL REFERENCES admins(username) ON DELETE CASCADE,
    code_hash BYTEA   NOT NULL,
    used_at   BIGINT,
    PRIMARY KEY (admin, code_hash)
);
CREATE TABLE admin_passkeys (
    id            TEXT    PRIMARY KEY,
    admin         TEXT    NOT NULL REFERENCES admins(username) ON DELETE CASCADE,
    credential_id BYTEA   NOT NULL UNIQUE,
    name          TEXT    NOT NULL,
    credential    TEXT    NOT NULL,
    created_at    BIGINT  NOT NULL,
    last_used     BIGINT
);
CREATE INDEX idx_admin_passkeys_admin ON admin_passkeys(admin);
CREATE TABLE admin_identities (
    id         TEXT    PRIMARY KEY,
    admin      TEXT    NOT NULL REFERENCES admins(username) ON DELETE CASCADE,
    issuer     TEXT    NOT NULL,
    subject    TEXT    NOT NULL,
    email      TEXT    NOT NULL DEFAULT '',
    created_at BIGINT  NOT NULL,
    last_login BIGINT,
    UNIQUE (issuer, subject)
);
CREATE INDEX idx_admin_identities_admin ON admin_identities(admin);
CREATE TABLE auth_challenges (
    token_hash BYTEA   PRIMARY KEY,
    kind       TEXT    NOT NULL,
    admin      TEXT    NOT NULL DEFAULT '',
    data       TEXT    NOT NULL DEFAULT '',
    attempts   BIGINT  NOT NULL DEFAULT 0,
    expires_at BIGINT  NOT NULL
);
CREATE INDEX idx_auth_challenges_expires ON auth_challenges(expires_at);
`,
	// v5 — the language of Telegram messages, as SQLite v16.
	`ALTER TABLE notify_channels ADD COLUMN language TEXT NOT NULL DEFAULT 'en';`,
	// v6 — the role an API token stands for, as SQLite v17.
	`ALTER TABLE api_tokens ADD COLUMN role TEXT NOT NULL DEFAULT '';`,
}
