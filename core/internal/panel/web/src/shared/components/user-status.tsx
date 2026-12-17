import type { UserStatus } from '@/shared/api/types';
import { i18n } from '@/shared/i18n';
import { cn } from '@/shared/lib/utils';

const LOOK: Record<UserStatus, { dot: string; text: string }> = {
  active: { dot: 'bg-emerald-400', text: 'text-emerald-400' },
  quota_exceeded: { dot: 'bg-chart-3', text: 'text-chart-3' },
  expired: { dot: 'bg-destructive', text: 'text-destructive' },
  revoked: { dot: 'bg-muted-foreground', text: 'text-muted-foreground' },
  on_hold: { dot: 'bg-chart-2', text: 'text-chart-2' },
};

export function statusLabel(status: UserStatus): string {
  return i18n.t(`common:status.${status}`);
}

/** A user's state as a coloured dot and word. */
export function UserStatusLabel({ status }: { status: UserStatus }) {
  const look = LOOK[status];
  return (
    <span className={cn('inline-flex items-center gap-1.5 text-xs', look.text)}>
      <span className={cn('size-1.5 rounded-full', look.dot)} aria-hidden />
      {statusLabel(status)}
    </span>
  );
}
