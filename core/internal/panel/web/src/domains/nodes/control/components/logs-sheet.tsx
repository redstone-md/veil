import { useState } from 'react';

import type { JoinedNode } from '@/shared/api/types';
import { Button } from '@/shared/ui/button';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/shared/ui/sheet';

import { useCommand, useQueueCommand } from '../api';
import { COMMAND_STATUS_LABEL } from '../labels';

/** Lines a logs request asks for. */
const LINES = 500;

type Props = { node: JoinedNode; open: boolean; onOpenChange: (open: boolean) => void };

/**
 * The node's newest log lines. Opening the sheet asks the node for them; they
 * arrive with its next poll, a few seconds later. Refresh asks again.
 */
export function LogsSheet({ node, open, onOpenChange }: Props) {
  const queue = useQueueCommand();
  const [commandId, setCommandId] = useState<string>();
  const [error, setError] = useState<string>();
  const command = useCommand(node.id, commandId).data;

  const request = () => {
    setError(undefined);
    queue.mutate(
      { id: node.id, kind: 'logs', lines: LINES },
      { onSuccess: (c) => setCommandId(c.id), onError: (e) => setError(e.message) },
    );
  };
  const openChange = (next: boolean) => {
    if (!next) setCommandId(undefined);
    onOpenChange(next);
  };

  const waiting =
    queue.isPending || command?.status === 'queued' || command?.status === 'delivered';
  return (
    <Sheet open={open} onOpenChange={openChange}>
      {/* Opening the sheet is the request: Radix fires this once per opening. */}
      <SheetContent className="w-full gap-0 sm:max-w-3xl" onOpenAutoFocus={request}>
        <SheetHeader className="border-b">
          <SheetTitle>Logs of {node.name}</SheetTitle>
          <SheetDescription>
            The newest {LINES} lines, with tokens, credentials and client addresses redacted.
          </SheetDescription>
        </SheetHeader>
        <div className="min-h-0 flex-1 overflow-auto p-4">
          {error && <p className="text-sm text-destructive">{error}</p>}
          {!error && waiting && (
            <p className="text-sm text-muted-foreground">Waiting for the node's next poll…</p>
          )}
          {command && !waiting && command.status !== 'ok' && (
            <p className="text-sm text-destructive">
              {COMMAND_STATUS_LABEL[command.status]}
              {command.error ? `: ${command.error}` : ''}
            </p>
          )}
          {command?.status === 'ok' && (
            <pre className="font-mono text-xs leading-relaxed break-all whitespace-pre-wrap">
              {command.output || 'The log is empty.'}
            </pre>
          )}
        </div>
        <SheetFooter className="border-t">
          <Button variant="outline" onClick={request} disabled={waiting}>
            Refresh
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}
