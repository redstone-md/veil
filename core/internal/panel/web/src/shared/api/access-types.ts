// Access and workspaces (core/internal/panel/authz, admins_api.go, tokens_api.go,
// workspaces_api.go).

/** A built-in admin role; GET /api/roles answers what each grants. */
export type Role = 'owner' | 'admin' | 'operator' | 'viewer' | 'billing';

/** An "area:verb" permission the API checks per route. */
export type Permission =
  | 'overview:read'
  | 'users:read'
  | 'users:links'
  | 'users:billing'
  | 'users:write'
  | 'users:delete'
  | 'groups:read'
  | 'groups:write'
  | 'nodes:read'
  | 'nodes:write'
  | 'nodes:manage'
  | 'settings:read'
  | 'settings:write'
  | 'admins:manage'
  | 'owners:manage'
  | 'tokens:manage'
  | 'audit:read'
  | 'metrics:read'
  | 'notifications:manage'
  | 'workspaces:manage'
  | 'backups:manage';

/** Who is signed in and what they may do. */
export type Me = {
  username: string;
  /** "" for an admin who holds roles in workspaces instead. */
  role: Role | '';
  permissions: Permission[];
  /** Set when the caller used an API token. */
  token?: { id: string; name: string };
  /** Every workspace for a panel-wide admin, else the caller's own with their role there. */
  workspaces: MeWorkspace[];
  /** Set for an admin who holds roles in workspaces rather than across the panel. */
  workspace_admin: boolean;
  /** Set for a session that may only add a second factor, which the panel requires. */
  enrollment_required?: boolean;
};

export type MeWorkspace = { id: string; name: string; role?: Role; permissions?: Permission[] };

/** A role an admin holds in one workspace. */
export type WorkspaceGrant = { workspace: string; role: Role };

export type Admin = {
  username: string;
  /** "" when the admin holds workspace roles instead. */
  role: Role | '';
  workspaces: WorkspaceGrant[];
  disabled: boolean;
  created_at: number;
  last_login?: number;
  /** Whether an authenticator app is set up, and how many passkeys the admin has. */
  totp: boolean;
  passkeys: number;
};

/** An omitted password makes the server generate a one-time one. */
/** Either a panel-wide role or workspace roles. */
export type CreateAdminBody = {
  username: string;
  role?: Role;
  workspaces?: WorkspaceGrant[];
  password?: string;
};

/** A generated password, shown once; absent when the caller chose one. */
export type PasswordAnswer = { admin?: Admin; password?: string };

export type ApiToken = {
  id: string;
  name: string;
  /** "vpt_<id>": the start of the token, to recognise it by. */
  prefix: string;
  scopes: Permission[];
  created_by: string;
  created_at: number;
  expires_at?: number;
  last_used_at?: number;
  last_used_ip?: string;
};

/** Either scopes or a role, whose token-grantable permissions become the scopes. */
export type CreateTokenBody = {
  name: string;
  scopes?: Permission[];
  role?: Role;
  expires_at?: number;
};

/** The secret is the whole token, shown once. */
export type TokenCreated = { token: ApiToken; secret: string };

export type RoleMatrix = {
  permissions: Permission[];
  roles: { role: Role; permissions: Permission[] }[];
  /** The permissions a token may carry. */
  token_permissions: Permission[];
  /** The roles an admin can hold in a workspace, with what they grant there. */
  workspace_roles: { role: Role; permissions: Permission[] }[];
};

/** Per-workspace limits; null is no limit. Traffic counts the current UTC month. */
export type WorkspaceQuota = {
  max_users: number | null;
  max_traffic_bytes: number | null;
  max_device_limit: number | null;
  max_groups: number | null;
};

/** A tenant of the panel: its users and groups, and limits on them. */
export type Workspace = {
  id: string;
  name: string;
  created_at: number;
  quota: WorkspaceQuota;
  usage: { users: number; groups: number; traffic_bytes: number };
};
