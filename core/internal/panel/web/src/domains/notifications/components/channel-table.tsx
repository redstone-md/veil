import { useTranslation } from 'react-i18next';
import { useState } from 'react';

import { useClock } from '@/shared/lib/clock';
import { i18n } from '@/shared/i18n';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { eventLabel } from '../labels';
import type { Channel, ChannelKind } from '../types';
import { ChannelActions } from './channel-actions';
import { ChannelDialog } from './channel-dialog';
import { DeliveryLogSheet } from './delivery-log-sheet';
import { LastDelivery } from './delivery-status';

function Destination({ channel }: { channel: Channel }) {
  const { t } = useTranslation('notifications');
  const where = channel.kind === 'webhook' ? channel.url : channel.chat_ids?.join(', ');
  return (
    <div className="grid min-w-0">
      <span className="flex items-center gap-2">
        {channel.name}
        {!channel.enabled && <Badge variant="outline">{t('table.paused')}</Badge>}
        {channel.allow_private && <Badge variant="outline">{t('table.private')}</Badge>}
      </span>
      <span className="truncate font-mono text-xs text-muted-foreground" title={where}>
        {where}
      </span>
    </div>
  );
}

function Events({ events }: { events: string[] }) {
  if (events.length === 0) return <span>{i18n.t('notifications:events.all')}</span>;
  return (
    <span title={events.map(eventLabel).join(', ')}>
      {events.length === 1
        ? eventLabel(events[0] ?? '')
        : i18n.t('notifications:table.eventCount', { count: events.length })}
    </span>
  );
}

/** The channels of one kind, with what each takes, how its last delivery went and its actions. */
export function ChannelTable({ kind, channels }: { kind: ChannelKind; channels: Channel[] }) {
  const now = useClock((s) => Math.floor(s / 60) * 60);
  const [editing, setEditing] = useState<Channel | 'new' | null>(null);
  const [log, setLog] = useState<Channel>();
  const { t } = useTranslation('notifications');

  return (
    <div className="grid gap-3">
      <div className="flex justify-end">
        <Button onClick={() => setEditing('new')}>{t(`table.add.${kind}`)}</Button>
      </div>
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            <TableRow>
              <TableHead className="pl-4">
                {kind === 'webhook' ? t('table.endpoint') : t('table.botChats')}
              </TableHead>
              <TableHead>{t('events.label')}</TableHead>
              <TableHead>{t('table.last')}</TableHead>
              <TableHead className="pr-4" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {channels.length === 0 && (
              <TableRow>
                <TableCell colSpan={4} className="py-8 text-center text-muted-foreground">
                  {t(`table.empty.${kind}`)}
                </TableCell>
              </TableRow>
            )}
            {channels.map((c) => (
              <TableRow key={c.id}>
                <TableCell className="max-w-80 pl-4">
                  <Destination channel={c} />
                </TableCell>
                <TableCell>
                  <Events events={c.events} />
                </TableCell>
                <TableCell>
                  <LastDelivery last={c.last} now={now} />
                </TableCell>
                <TableCell className="pr-4">
                  <ChannelActions
                    channel={c}
                    onEdit={() => setEditing(c)}
                    onLog={() => setLog(c)}
                  />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      {editing && (
        <ChannelDialog
          key={editing === 'new' ? 'new' : editing.id}
          kind={kind}
          channel={editing === 'new' ? undefined : editing}
          open
          onOpenChange={(o) => !o && setEditing(null)}
        />
      )}
      <DeliveryLogSheet channel={log} onClose={() => setLog(undefined)} />
    </div>
  );
}
