// Node profiles and commands (core/internal/panel/node_profiles_api.go,
// node_commands_api.go, core/internal/nodeprofile).

export type ProfileTransportType = 'quic' | 'wss' | 'reality';

export type ProfileTransport = {
  type: ProfileTransportType;
  /** ":port" or "ip:port". */
  listen: string;
  /** WSS only. */
  path?: string;
  /** Reality only. */
  target_sni?: string;
  target_addr?: string;
};

/** Fields left out keep the node's YAML; an empty deny list clears it. */
export type ProfileSettings = {
  transports?: ProfileTransport[];
  deny_domains?: string[];
  deny_cidrs?: string[];
};

export type NodeProfile = {
  id: string;
  name: string;
  settings: ProfileSettings;
  /** Grows with every change of the settings. */
  revision: number;
  created_at: number;
  updated_at: number;
  node_ids: string[];
};

export type ProfileBody = { name?: string; settings?: ProfileSettings };

export type CommandKind = 'restart' | 'update' | 'logs' | 'drain' | 'undrain';

export type CommandStatus = 'queued' | 'delivered' | 'ok' | 'failed' | 'unsupported' | 'expired';

export type NodeCommand = {
  id: string;
  node_id: string;
  kind: CommandKind;
  lines?: number;
  status: CommandStatus;
  created_by: string;
  created_at: number;
  delivered_at?: number;
  finished_at?: number;
  /** A logs command's log; only in GET /api/nodes/{id}/commands/{command}. */
  output?: string;
  error?: string;
};

/** One node's answer to a bulk command: the queued command, or a refusal's code and sentence. */
export type BulkResult = { node_id: string; command?: NodeCommand; code?: string; error?: string };
