// TypeScript declarations for @veil/node.
//
// Mirrors the napi-derive surface in src/lib.rs. Hand-maintained
// rather than emitted by `napi build` so the published .d.ts stays
// readable and reviewable in PRs.

/**
 * One Veil VPN client session. Construct with a JSON or YAML
 * configuration string, call `start()` to bring the session up,
 * and `stop()` (or `destroy()`) to tear it down.
 */
export class Veil {
  /** Throws if the configuration text cannot be parsed. */
  constructor(configText: string);

  /**
   * Bring the session up. The optional callback fires once per
   * runtime event on the Node event loop. Do not block inside it.
   */
  start(callback?: (event: VeilEvent) => void): void;

  /** Request a graceful stop; returns immediately. */
  stop(): void;

  /** JSON-encoded {@link VeilMetrics} snapshot (parse with JSON.parse). */
  metricsJson(): string;

  /** Tear the instance down. Subsequent calls throw. */
  destroy(): void;
}

/**
 * Shape of the JSON returned by {@link Veil.metricsJson}. Fields are
 * additive across libveil releases; treat unknown keys as optional.
 */
export interface VeilMetrics {
  running: boolean;
  bytes_tx: number;
  bytes_rx: number;
  /** A session is established (false while reconnecting). */
  connected?: boolean;
  transport?: string;
  remote?: string;
  /** "aes-256-gcm" | "chacha20-poly1305" */
  cipher?: string;
  /** Smoothed session RTT in milliseconds. */
  rtt_ms?: number;
  uptime_s?: number;
  /** Open multiplexed streams. */
  streams?: number;
  reconnects?: number;
  /** Bytes/second over the last second. */
  rate_tx_bps?: number;
  rate_rx_bps?: number;
  /** The connected server denies a known preset (preset:ru), so its targets go direct whatever the local rules say. */
  direct_required?: boolean;
}

/** Categories of runtime event delivered to the start() callback. */
export type VeilEventType =
  | 1 // Connected
  | 2 // Disconnected
  | 3 // Error
  | 4 // Traffic
  | 5 // TransportSwitch
  | 6; // Stopped: the session ended on its own and will not reconnect

export interface VeilEvent {
  type: VeilEventType;
  message: string;
  transport: string;
  remote: string;
  bytes_tx: number;
  bytes_rx: number;
}

/** Library version metadata as a JSON-encoded string. */
export function libraryVersion(): string;
