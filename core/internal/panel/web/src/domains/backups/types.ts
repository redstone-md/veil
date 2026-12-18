// Backups (core/internal/panel/backups_api.go).

/** The schedule of the panel's own snapshots. */
export type BackupSettings = {
  enabled: boolean;
  interval_hours: number;
  keep: number;
};

/** One snapshot in the backup directory; created_at is unix seconds. */
export type BackupFile = { name: string; size: number; created_at: number };

/** GET /api/backups. `available` is false when the panel has no backup directory, and so takes no snapshots. */
export type Backups = {
  available: boolean;
  dir?: string;
  settings: BackupSettings;
  last_attempt_at?: number;
  last_error?: string;
  snapshots: BackupFile[];
};
