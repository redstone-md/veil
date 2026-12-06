// Mirrors the panel API's JSON (core/internal/panel/api.go). Times are unix
// seconds; optional fields are omitted by the server when empty.

export type UserStatus = 'active' | 'revoked' | 'expired' | 'quota_exceeded';

export type NodeBytes = { node_id: string; bytes: number };

export type User = {
  id: string;
  name: string;
  created_at: number;
  expires_at?: number;
  quota_bytes?: number;
  used_bytes: number;
  last_seen?: number;
  status: UserStatus;
  usage_by_node: NodeBytes[];
};

export type CreateUserBody = {
  name: string;
  quota_bytes?: number;
  expires_at?: number;
};

/** Absent fields stay as they are; the clear_* flags remove the limit. */
export type PatchUserBody = {
  status?: Extract<UserStatus, 'active' | 'revoked'>;
  quota_bytes?: number;
  clear_quota?: boolean;
  expires_at?: number;
  clear_expiry?: boolean;
};

export type UserLink = {
  node_id: string;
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
};

export type Node = {
  id: string;
  name: string;
  created_at: number;
  last_poll?: number;
  online: boolean;
  remote_addr: string;
  info?: NodeInfo;
  rate_bps: number;
  used_month: number;
};

export type NewNode = { token: string; command: string; expires_at: number };

export type RatePoint = { t: number; bps: number };

export type Overview = {
  users_total: number;
  users_active: number;
  users_with_quota: number;
  users_at_quota: number;
  bytes_used_month: number;
  nodes_total: number;
  nodes_online: number;
  rate_bps: number;
  rate_series: RatePoint[];
};

export type Credentials = { username: string; password: string };
