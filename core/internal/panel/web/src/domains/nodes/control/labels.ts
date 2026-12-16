import type { ProfileState } from '@/shared/api/types';

import type { CommandKind, CommandStatus } from './types';

export const COMMAND_LABEL: Record<CommandKind, string> = {
  restart: 'Restart',
  update: 'Update',
  logs: 'Logs',
  drain: 'Drain',
  undrain: 'Undrain',
};

export const COMMAND_STATUS_LABEL: Record<CommandStatus, string> = {
  queued: 'Waiting for the node',
  delivered: 'Running',
  ok: 'Done',
  failed: 'Failed',
  unsupported: 'Not supported',
  expired: 'Expired',
};

/** Badge colour per command status, in the theme's tones. */
export const COMMAND_STATUS_TONE: Record<CommandStatus, string> = {
  queued: 'text-muted-foreground',
  delivered: 'text-chart-3',
  ok: 'text-emerald-400',
  failed: 'text-destructive',
  unsupported: 'text-destructive',
  expired: 'text-muted-foreground',
};

export const PROFILE_STATE_LABEL: Record<ProfileState['state'], string> = {
  none: 'YAML only',
  applied: 'Applied',
  pending: 'Pending',
  failed: 'Failed',
  unsupported: 'Node too old',
};

export const PROFILE_STATE_TONE: Record<ProfileState['state'], string> = {
  none: 'text-muted-foreground',
  applied: 'text-emerald-400',
  pending: 'text-chart-3',
  failed: 'text-destructive',
  unsupported: 'text-destructive',
};
