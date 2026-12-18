// Mirrors the panel API's JSON (core/internal/panel/*_api.go). Times are unix
// seconds; optional fields are omitted by the server when empty.

/** on_hold: the expiry starts at the user's first connection. */
export type UserStatus = 'active' | 'revoked' | 'expired' | 'quota_exceeded' | 'on_hold';

/** When a user's traffic goes back to zero; times are UTC. */
export type ResetStrategy = 'month' | 'day' | 'week' | 'rolling_30' | 'never';

export type NodeBytes = { node_id: string; bytes: number };

export type User = {
  id: string;
  name: string;
  /** The workspace the user belongs to; fixed once created. */
  workspace: string;
  created_at: number;
  expires_at?: number;
  quota_bytes?: number;
  used_bytes: number;
  last_seen?: number;
  status: UserStatus;
  usage_by_node: NodeBytes[];
  /** Group IDs; the user's link carries every node of these groups. */
  groups: string[];
  /** Null follows the panel default; 0 is unlimited. */
  device_limit: number | null;
  /** The device limit the user really gets, 0 for unlimited: on the panel default, the default under their workspace's cap. */
  effective_device_limit: number;
  /** How many devices have connected with this user's key. */
  devices: number;
  note: string;
  tags: string[];
  reset_strategy: ResetStrategy;
  /** Absent for a lifetime quota ("never"). */
  next_reset_at?: number;
  /** Set while on hold: the expiry, in days, that starts at the first connection. */
  on_hold_days?: number;
};

/** Absent groups join the default group; an absent device limit follows the default. */
export type CreateUserBody = {
  name: string;
  /** Absent: the caller's only workspace, or Default. */
  workspace?: string;
  quota_bytes?: number;
  expires_at?: number;
  groups?: string[];
  device_limit?: number;
  note?: string;
  tags?: string[];
  /** Absent follows the panel default. */
  reset_strategy?: ResetStrategy;
  /** Instead of expires_at: the expiry starts this many days after the first connection. */
  on_hold_days?: number;
};

/** Absent fields stay as they are; the clear_* flags remove the limit. */
export type PatchUserBody = {
  status?: Extract<UserStatus, 'active' | 'revoked'>;
  quota_bytes?: number;
  clear_quota?: boolean;
  expires_at?: number;
  clear_expiry?: boolean;
  groups?: string[];
  device_limit?: number;
  /** Back to the panel default. */
  clear_device_limit?: boolean;
  note?: string;
  /** Replaces the user's tags; an empty list clears them. */
  tags?: string[];
  reset_strategy?: ResetStrategy;
  /** Puts the user on hold; their expiry is cleared. */
  on_hold_days?: number;
  clear_on_hold?: boolean;
};

/** One row of POST /api/users/import; error is an API error code. */
export type ImportRow = { row: number; name: string; id?: string; error?: string };

export type ImportReport = { dry_run: boolean; created: number; rows: ImportRow[] };

/** One link for every node of the user's groups. */
export type UserLink = {
  link: string;
  /** Base64 PNG; absent when the QR code could not be drawn. */
  qr_png?: string;
};

export type Transport = { type: string; addr: string; sni?: string; path?: string };

export type NodeInfo = {
  version: string;
  uptime_s: number;
  sessions: number;
  public_host?: string;
  static_pubkey_b64: string;
  transports: Transport[];
  /** What the node does on command; absent on releases before node profiles. */
  capabilities?: NodeCapability[];
  /** Set while the node refuses new sessions. */
  draining?: boolean;
};

export type NodeCapability = 'profile' | 'restart' | 'update' | 'logs' | 'drain';

/** How the node's profile compares with what it runs. */
export type ProfileState = {
  state: 'none' | 'applied' | 'pending' | 'failed' | 'unsupported';
  /** The revision the node reported. */
  revision?: number;
  error?: string;
};

/**
 * A joined node as a workspace admin sees it (ADR-0009): that it serves
 * their groups, where it is and whether it is up. Online when it polled
 * within the last 30 s.
 */
export type WorkspaceNode = {
  id: string;
  name: string;
  state: 'online' | 'offline';
  created_at: number;
  last_poll?: number;
  /** The groups it serves the users of; never empty. */
  group_ids: string[];
  /** ISO 3166-1 alpha-2, "" when not set. */
  country: string;
  region: string;
};

/**
 * A joined node as panel-wide readers see it: also its address, load,
 * setup and cap, which are the panel's and every tenant's.
 */
export type FullNode = WorkspaceNode & {
  remote_addr: string;
  /** Absent until the node's first poll. */
  info?: NodeInfo;
  rate_bps: number;
  used_month: number;
  /** The node profile assigned, "" for none. */
  profile_id: string;
  profile: ProfileState;
  traffic: NodeTraffic;
  /** What the node costs; absent under a workspace filter. */
  billing?: NodeBilling;
};

/** A node that has joined, in whichever view the caller gets. */
export type JoinedNode = FullNode | WorkspaceNode;

/** A node's traffic cap and consumption multiplier; `used` is raw bytes this cap period. */
export type NodeTraffic = {
  cap_bytes: number | null;
  alert_pct: number | null;
  /** Day of month (UTC) the cap period starts, 1-28. */
  reset_day: number;
  multiplier: number;
  used: number;
  period_start: number;
  cap_reached: boolean;
};

export type NodeBilling = {
  provider: string;
  monthly_cost: number | null;
  currency: string;
  billing_day: number | null;
  /** YYYY-MM-DD, with a billing day. */
  next_renewal?: string;
  notes: string;
};

/** The body of PUT /api/nodes/{id}/details; every field is replaced. */
export type NodeDetailsBody = {
  country: string;
  region: string;
  traffic_cap_bytes: number | null;
  traffic_alert_pct: number | null;
  traffic_reset_day: number;
  consumption_multiplier: number;
  provider: string;
  monthly_cost: number | null;
  currency: string;
  billing_day: number | null;
  notes: string;
};

/** GET /api/nodes/billing: monthly cost per currency and renewals within 7 days. */
export type FleetBilling = {
  costs: {
    currency: string;
    monthly_cost: number;
    nodes: number;
    bytes_month: number;
    /** Per decimal TB served this month; null before any traffic. */
    cost_per_tb: number | null;
  }[];
  renewals: {
    node_id: string;
    name: string;
    provider: string;
    renews_on: string;
    days_left: number;
    monthly_cost: number | null;
    currency: string;
  }[];
};

/** A join command no node has used yet. Its ID is the join token's ("join-…"). */
export type WaitingNode = {
  id: string;
  name: string;
  state: 'waiting';
  expires_at: number;
  /** The group it joins when it connects; its groups can change only after that. */
  group_ids: string[];
};

/** One item of GET /api/nodes: joined nodes first, then waiting ones. */
export type Node = JoinedNode | WaitingNode;

/** A fresh join command, from creating a node or re-issuing a waiting one's token. */
export type JoinCommand = { token: string; command: string; expires_at: number };

/** A set of nodes; a user reaches the nodes of the groups they are in. */
export type Group = { id: string; name: string; workspace: string; nodes: number; users: number };

/** What a new user starts with, and the device limit of users that follow the default (0 is unlimited). */
export type Defaults = {
  group_id: string;
  device_limit: number;
  reset_strategy: ResetStrategy;
  /** Days the audit log keeps an entry; omitted on save keeps the current value. */
  audit_retention_days?: number;
  /** Days hourly usage history is kept (7–90); omitted on save keeps the current value. */
  usage_hourly_retention_days?: number;
  /** Days daily usage history is kept (30–3650); omitted on save keeps the current value. */
  usage_daily_retention_days?: number;
};

/** A device that has connected with a user's key. last_node is a node ID. */
export type Device = {
  id: string;
  name: string;
  first_seen: number;
  last_seen: number;
  last_node: string;
};

export type Version = { version: string; commit: string; date: string };

export type RatePoint = { t: number; bps: number };

export type Overview = {
  users_total: number;
  /** Active users only; on-hold users, who have not connected yet, are users_on_hold. */
  users_active: number;
  users_on_hold: number;
  users_with_quota: number;
  users_at_quota: number;
  bytes_used_month: number;
  nodes_total: number;
  nodes_online: number;
  /** Absent for a workspace-scoped caller: a node's load is every tenant's. */
  rate_bps?: number;
  /** Empty when narrowed to workspaces (a workspace admin, or the workspace filter). */
  rate_series: RatePoint[];
};

export type Credentials = { username: string; password: string };

/** One audit log entry: who did what to which target, from where. */
export type AuditEntry = {
  id: number;
  at: number;
  /** An admin's username, "system" for the panel's own changes, or "" for an unknown caller. */
  actor: string;
  /** Set when the admin acted through an API token. */
  token?: { id: string; name: string };
  ip: string;
  /** A stable code such as "user.create". */
  action: string;
  target?: { type: string; id: string; label?: string };
  /** Changed fields under "changes" as {from, to}, and other facts by name. */
  detail: Record<string, unknown>;
  /** The workspace the entry belongs to; absent for panel-wide changes. */
  workspace?: string;
};

/** One page of the audit log, newest first; next_cursor is null on the last. */
export type AuditPage = { items: AuditEntry[]; next_cursor: string | null };

/** What the audit log is filtered by; empty fields match everything. */
export type AuditFilter = {
  actor?: string;
  /** An action code, or "family.*". */
  action?: string;
  target?: string;
  /** Unix seconds. */
  since?: number;
  until?: number;
};

// The access and workspace types live in their own file; importers keep one path.
export type * from './access-types';
export type * from './signin-types';
