import { formatClock, formatDate } from '@/shared/lib/format';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/shared/ui/sheet';

import { useAttempts } from '../api';
import { eventLabel } from '../labels';
import type { Channel } from '../types';
import { AttemptBadge } from './delivery-status';

/** A channel's latest delivery attempts, newest first, with errors in full. */
export function DeliveryLogSheet({ channel, onClose }: { channel?: Channel; onClose: () => void }) {
  const attempts = useAttempts(channel?.id).data;
  return (
    <Sheet open={channel !== undefined} onOpenChange={(next) => !next && onClose()}>
      <SheetContent className="w-full gap-0 sm:max-w-lg">
        {channel && (
          <>
            <SheetHeader className="border-b">
              <SheetTitle>Deliveries to {channel.name}</SheetTitle>
              <SheetDescription>
                The latest attempts. Failures are retried after 1 min, 5 min, 30 min, 2 h and 12 h.
              </SheetDescription>
            </SheetHeader>
            <ol className="grid flex-1 content-start overflow-y-auto">
              {attempts?.length === 0 && (
                <li className="p-4 text-sm text-muted-foreground">Nothing sent yet.</li>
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
                      {formatDate(a.at)}, {formatClock(a.at)} · {a.duration_ms} ms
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
