import { i18n } from '@/shared/i18n';
import { formatAgo } from '@/shared/lib/format';
import { Badge } from '@/shared/ui/badge';

import type { Attempt } from '../types';

/** How an attempt went in one word: OK, the status answered, or Failed when none came. */
export function attemptResult(a: Attempt): string {
  if (a.ok) return i18n.t('notifications:delivery.ok');
  return a.status_code ? String(a.status_code) : i18n.t('notifications:delivery.failed');
}

/** A delivery outcome as a badge, the error on hover. */
export function AttemptBadge({ attempt }: { attempt: Attempt }) {
  return (
    <Badge
      variant={attempt.ok ? 'secondary' : 'destructive'}
      title={attempt.error}
      className="font-mono"
    >
      {attemptResult(attempt)}
    </Badge>
  );
}

/** A channel's last delivery: its outcome and when, or that nothing was sent yet. */
export function LastDelivery({ last, now }: { last?: Attempt; now: number }) {
  if (!last) {
    return <span className="text-muted-foreground">{i18n.t('notifications:delivery.none')}</span>;
  }
  return (
    <div className="flex items-center gap-2">
      <AttemptBadge attempt={last} />
      <span className="text-muted-foreground">{formatAgo(last.at, now)}</span>
    </div>
  );
}
