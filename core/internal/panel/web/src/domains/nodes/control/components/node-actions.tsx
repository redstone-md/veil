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

/** What each confirmed command does to the node, for its dialog. */
const CONFIRM: Partial<Record<CommandKind, { title: string; body: string; action: string }>> = {
  restart: {
    title: 'Restart',
    body: 'The node restarts its process at its next poll. Every session on it ends and clients reconnect within seconds.',
    action: 'Restart',
  },
  update: {
    title: 'Update',
    body: 'The node installs the latest release, checks its checksum and restarts. Sessions end during the restart.',
    action: 'Update',
  },
  drain: {
    title: 'Drain',
    body: 'The node stops accepting new connections and leaves the links clients pick nodes from. Sessions in progress carry on.',
    action: 'Drain',
  },
};

type Props = { node: JoinedNode; fleet: boolean; onLogs: () => void };

/** The node's Actions menu: restart, update, drain or undrain, and its log. */
export function NodeActions({ node, fleet, onLogs }: Props) {
  const queue = useQueueCommand();
  const [confirm, setConfirm] = useState<CommandKind | null>(null);
  const caps = node.info?.capabilities ?? [];
  const can = (c: NodeCapability) => caps.includes(c);
  const draining = node.info?.draining ?? false;

  const send = (kind: CommandKind) =>
    queue.mutate(
      { id: node.id, kind },
      {
        onSuccess: () => toast.success(`${node.name}: ${kind} sent, it runs at the next poll`),
        onError: (e) => toast.error(e.message),
      },
    );

  const step = confirm ? CONFIRM[confirm] : undefined;
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline">
            Actions
            <ChevronDown />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem disabled={!can('logs')} onSelect={onLogs}>
            View logs
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem disabled={!can('restart')} onSelect={() => setConfirm('restart')}>
            Restart
          </DropdownMenuItem>
          <DropdownMenuItem disabled={!can('update')} onSelect={() => setConfirm('update')}>
            Update to the latest release
          </DropdownMenuItem>
          {fleet &&
            (draining ? (
              <DropdownMenuItem disabled={!can('drain')} onSelect={() => send('undrain')}>
                Undrain
              </DropdownMenuItem>
            ) : (
              <DropdownMenuItem disabled={!can('drain')} onSelect={() => setConfirm('drain')}>
                Drain
              </DropdownMenuItem>
            ))}
          {caps.length === 0 && (
            <p className="max-w-56 px-2 py-1.5 text-xs text-muted-foreground">
              This node runs an older release. Update it by hand to manage it from here.
            </p>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {step && confirm && (
        <Confirm
          open
          onOpenChange={(open) => !open && setConfirm(null)}
          title={`${step.title} ${node.name}?`}
          description={step.body}
          action={step.action}
          onConfirm={() => {
            send(confirm);
            setConfirm(null);
          }}
        />
      )}
    </>
  );
}
