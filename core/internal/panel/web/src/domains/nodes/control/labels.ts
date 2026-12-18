import type { ProfileState } from '@/shared/api/types';
import { i18n } from '@/shared/i18n';

import type { CommandKind, CommandStatus } from './types';

/** A node command's name, as menus and the history show it. */
export function commandLabel(kind: CommandKind): string {
  return i18n.t(`nodes:command.kind.${kind}`);
}

/** What became of a node command, in words. */
export function commandStatusLabel(status: CommandStatus): string {
  return i18n.t(`nodes:command.status.${status}`);
}

/** Badge colour per command status, in the theme's tones. */
export const COMMAND_STATUS_TONE: Record<CommandStatus, string> = {
  queued: 'text-muted-foreground',
  delivered: 'text-chart-3',
  ok: 'text-emerald-400',
  failed: 'text-destructive',
  unsupported: 'text-destructive',
  expired: 'text-muted-foreground',
};

/** Whether a node runs its profile, in words. */
export function profileStateLabel(state: ProfileState['state']): string {
  return i18n.t(`nodes:profileState.${state}`);
}

export const PROFILE_STATE_TONE: Record<ProfileState['state'], string> = {
  none: 'text-muted-foreground',
  applied: 'text-emerald-400',
  pending: 'text-chart-3',
  failed: 'text-destructive',
  unsupported: 'text-destructive',
};
