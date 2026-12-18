import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { wordsOrCode, wordsOrGeneric } from '@/shared/api/client';
import type { FullNode } from '@/shared/api/types';
import { formatNumber } from '@/shared/lib/format';
import { Confirm } from '@/shared/components/confirm';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';

import { useBulkCommand } from '../api';
import { commandLabel } from '../labels';
import type { CommandKind } from '../types';

/** The commands that ask first, with what each does to the nodes. */
const ASKS = { restart: 'bulkRestart', update: 'bulkUpdate', drain: 'bulkDrain' } as const;
type Asked = keyof typeof ASKS;

const KINDS: (Asked | 'undrain')[] = ['restart', 'update', 'drain', 'undrain'];

type Props = { nodes: FullNode[]; onClear: () => void };

/** Runs one command on every selected node and says which refused it. */
export function BulkActions({ nodes, onClear }: Props) {
  const { t } = useTranslation('nodes', { keyPrefix: 'command' });
  const bulk = useBulkCommand();
  const [kind, setKind] = useState<Asked | null>(null);
  const names = new Map(nodes.map((n) => [n.id, n.name]));

  const run = (k: CommandKind) =>
    bulk.mutate(
      { kind: k, node_ids: nodes.map((n) => n.id) },
      {
        onSuccess: ({ results }) => {
          const refused = results.filter((r) => r.error);
          const sent = results.length - refused.length;
          if (sent > 0)
            toast.success(
              t('bulkSent', {
                command: commandLabel(k),
                sent: formatNumber(sent),
                count: results.length,
              }),
            );
          if (refused.length > 0) {
            toast.error(t('bulkRefused', { count: refused.length, command: commandLabel(k) }), {
              description: refused
                .map(
                  (r) =>
                    `${names.get(r.node_id) ?? r.node_id}: ${r.code ? wordsOrGeneric(r.code) : wordsOrCode(r.error ?? '')}`,
                )
                .join('\n'),
            });
          }
          onClear();
        },
      },
    );

  return (
    <div className="flex items-center gap-2 rounded-md border bg-muted/50 px-2.5 py-1.5 text-sm">
      <span className="flex-1">{t('selected', { count: nodes.length })}</span>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button size="sm" variant="outline" disabled={bulk.isPending}>
            {t('run')}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {KINDS.map((k) => (
            <DropdownMenuItem key={k} onSelect={() => (k === 'undrain' ? run(k) : setKind(k))}>
              {commandLabel(k)}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <Button size="sm" variant="ghost" onClick={onClear}>
        {t('clear')}
      </Button>
      {kind && (
        <Confirm
          open
          onOpenChange={(open) => !open && setKind(null)}
          title={t('bulkTitle', { command: commandLabel(kind), count: nodes.length })}
          description={t(ASKS[kind])}
          action={commandLabel(kind)}
          onConfirm={() => {
            run(kind);
            setKind(null);
          }}
        />
      )}
    </div>
  );
}
