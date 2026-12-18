import { useTranslation } from 'react-i18next';
import { ChevronDown } from 'lucide-react';
import { useState } from 'react';
import { toast } from 'sonner';

import type { JoinedNode, NodeCapability } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';

import { useQueueCommand } from '../api';
import type { CommandKind } from '../types';
import { commandLabel } from '../labels';

/** The commands that ask first; each has its own words under command.confirm. */
const CONFIRMED = ['restart', 'update', 'drain'] as const;
type Confirmed = (typeof CONFIRMED)[number];

type Props = { node: JoinedNode; fleet: boolean; onLogs: () => void };

/** The node's Actions menu: restart, update, drain or undrain, and its log. */
export function NodeActions({ node, fleet, onLogs }: Props) {
  const { t } = useTranslation('nodes', { keyPrefix: 'command' });
  const queue = useQueueCommand();
  const [confirm, setConfirm] = useState<Confirmed | null>(null);
  const caps = node.info?.capabilities ?? [];
  const can = (c: NodeCapability) => caps.includes(c);
  const draining = node.info?.draining ?? false;

  const send = (kind: CommandKind) =>
    queue.mutate(
      { id: node.id, kind },
      {
        onSuccess: () =>
          toast.success(t('queued', { name: node.name, command: commandLabel(kind) })),
        onError: (e) => toast.error(e.message),
      },
    );

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline">
            {t('actions')}
            <ChevronDown />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem disabled={!can('logs')} onSelect={onLogs}>
            {t('viewLogs')}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem disabled={!can('restart')} onSelect={() => setConfirm('restart')}>
            {commandLabel('restart')}
          </DropdownMenuItem>
          <DropdownMenuItem disabled={!can('update')} onSelect={() => setConfirm('update')}>
            {t('updateLatest')}
          </DropdownMenuItem>
          {fleet &&
            (draining ? (
              <DropdownMenuItem disabled={!can('drain')} onSelect={() => send('undrain')}>
                {commandLabel('undrain')}
              </DropdownMenuItem>
            ) : (
              <DropdownMenuItem disabled={!can('drain')} onSelect={() => setConfirm('drain')}>
                {commandLabel('drain')}
              </DropdownMenuItem>
            ))}
          {caps.length === 0 && (
            <p className="max-w-56 px-2 py-1.5 text-xs text-muted-foreground">{t('older')}</p>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {confirm && (
        <Confirm
          open
          onOpenChange={(open) => !open && setConfirm(null)}
          title={t('confirmTitle', { command: commandLabel(confirm), name: node.name })}
          description={t(`confirm.${confirm}`)}
          action={commandLabel(confirm)}
          onConfirm={() => {
            send(confirm);
            setConfirm(null);
          }}
        />
      )}
    </>
  );
}
