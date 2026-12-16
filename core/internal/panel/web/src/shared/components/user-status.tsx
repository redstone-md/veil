import type { UserStatus } from '@/shared/api/types';
import { cn } from '@/shared/lib/utils';

const LOOK: Record<UserStatus, { label: string; dot: string; text: string }> = {
  active: { label: 'Active', dot: 'bg-emerald-400', text: 'text-emerald-400' },
  quota_exceeded: { label: 'Limited', dot: 'bg-chart-3', text: 'text-chart-3' },
  expired: { label: 'Expired', dot: 'bg-destructive', text: 'text-destructive' },
  revoked: { label: 'Disabled', dot: 'bg-muted-foreground', text: 'text-muted-foreground' },
  on_hold: { label: 'On hold', dot: 'bg-chart-2', text: 'text-chart-2' },
};

export function statusLabel(status: UserStatus): string {
  return LOOK[status].label;
}

/** A user's state as a coloured dot and word. */
export function UserStatusLabel({ status }: { status: UserStatus }) {
  const look = LOOK[status];
  return (
    <span className={cn('inline-flex items-center gap-1.5 text-xs', look.text)}>
      <span className={cn('size-1.5 rounded-full', look.dot)} aria-hidden />
      {look.label}
    </span>
  );
}
