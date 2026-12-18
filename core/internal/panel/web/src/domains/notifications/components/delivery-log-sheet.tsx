import { useTranslation } from 'react-i18next';
import { formatClock, formatDate } from '@/shared/lib/format';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/shared/ui/sheet';

import { useAttempts } from '../api';
import { eventLabel } from '../labels';
import type { Channel } from '../types';
import { AttemptBadge } from './delivery-status';

/** A channel's latest delivery attempts, newest first, with errors in full. */
export function DeliveryLogSheet({ channel, onClose }: { channel?: Channel; onClose: () => void }) {
  const attempts = useAttempts(channel?.id).data;
  const { t } = useTranslation('notifications');
  return (
    <Sheet open={channel !== undefined} onOpenChange={(next) => !next && onClose()}>
      <SheetContent className="w-full gap-0 sm:max-w-lg">
        {channel && (
          <>
            <SheetHeader className="border-b">
              <SheetTitle>{t('delivery.title', { name: channel.name })}</SheetTitle>
              <SheetDescription>{t('delivery.description')}</SheetDescription>
            </SheetHeader>
            <ol className="grid flex-1 content-start overflow-y-auto">
              {attempts?.length === 0 && (
                <li className="p-4 text-sm text-muted-foreground">{t('delivery.noneYet')}</li>
              )}
              {attempts?.map((a, i) => (
                <li
                  key={`${a.at}-${a.event_id}-${i}`}
                  className="grid gap-1 border-b px-4 py-3 text-sm"
                >
                  <div className="flex items-center gap-2">
                    <AttemptBadge attempt={a} />
                    <span className="font-medium">{eventLabel(a.event_type)}</span>
                    {a.target && (
                      <span className="font-mono text-xs text-muted-foreground">{a.target}</span>
                    )}
                    <span className="ml-auto text-xs text-muted-foreground tabular-nums">
                      {formatDate(a.at)}, {formatClock(a.at)} ·{' '}
                      {t('delivery.ms', { count: a.duration_ms })}
                    </span>
                  </div>
                  {a.error && <p className="break-all text-destructive">{a.error}</p>}
                </li>
              ))}
            </ol>
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}
