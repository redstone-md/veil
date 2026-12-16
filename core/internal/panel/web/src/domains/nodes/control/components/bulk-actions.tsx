import { useState } from 'react';
import { toast } from 'sonner';

import type { JoinedNode } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';

import { useBulkCommand } from '../api';
import { COMMAND_LABEL } from '../labels';
import type { CommandKind } from '../types';

const KINDS: CommandKind[] = ['restart', 'update', 'drain', 'undrain'];

type Props = { nodes: JoinedNode[]; onClear: () => void };

/** Runs one command on every selected node and says which refused it. */
export function BulkActions({ nodes, onClear }: Props) {
  const bulk = useBulkCommand();
  const [kind, setKind] = useState<CommandKind | null>(null);
  const names = new Map(nodes.map((n) => [n.id, n.name]));

  const run = (k: CommandKind) =>
    bulk.mutate(
      { kind: k, node_ids: nodes.map((n) => n.id) },
      {
        onSuccess: ({ results }) => {
          const refused = results.filter((r) => r.error);
          const sent = results.length - refused.length;
          if (sent > 0)
            toast.success(`${COMMAND_LABEL[k]} sent to ${sent} of ${results.length} nodes`);
          if (refused.length > 0) {
            toast.error(`${refused.length} nodes refused ${k}`, {
              description: refused
                .map((r) => `${names.get(r.node_id) ?? r.node_id}: ${r.error}`)
                .join('\n'),
            });
          }
          onClear();
        },
        onError: (e) => toast.error(e.message),
      },
    );

  return (
    <div className="flex items-center gap-2 rounded-md border bg-muted/50 px-2.5 py-1.5 text-sm">
      <span className="flex-1">{nodes.length} selected</span>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button size="sm" variant="outline" disabled={bulk.isPending}>
            Run
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {KINDS.map((k) => (
            <DropdownMenuItem key={k} onSelect={() => (k === 'undrain' ? run(k) : setKind(k))}>
              {COMMAND_LABEL[k]}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <Button size="sm" variant="ghost" onClick={onClear}>
        Clear
      </Button>
      {kind && (
        <Confirm
          open
          onOpenChange={(open) => !open && setKind(null)}
          title={`${COMMAND_LABEL[kind]} ${nodes.length} nodes?`}
          description={
            kind === 'drain'
              ? 'They stop accepting new connections and leave clients’ links. Sessions in progress carry on.'
              : 'Each node restarts at its next poll; its sessions end and clients reconnect.'
          }
          action={COMMAND_LABEL[kind]}
          onConfirm={() => {
            run(kind);
            setKind(null);
          }}
        />
      )}
    </div>
  );
}
