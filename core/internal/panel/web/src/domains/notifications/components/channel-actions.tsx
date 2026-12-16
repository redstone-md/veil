import { MoreHorizontal } from 'lucide-react';
import { useState } from 'react';
import { toast } from 'sonner';

import { SecretOnce } from '@/domains/access/components/secret-once';
import { Confirm } from '@/shared/components/confirm';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';

import { useDeleteChannel, usePatchChannel, useRotateSecret, useTestChannel } from '../api';
import type { Attempt, Channel } from '../types';
import { attemptResult } from './delivery-status';

const failed = (e: Error) => toast.error(e.message);

/** A test's outcome in one line per destination. */
function testSummary(name: string, attempts: Attempt[]) {
  const bad = attempts.filter((a) => !a.ok);
  if (bad.length === 0) {
    toast.success(`Test delivered to ${name}`);
    return;
  }
  toast.error(`Test to ${name} failed`, {
    description: bad
      .map((a) => [a.target, attemptResult(a), a.error].filter(Boolean).join(': '))
      .join('\n'),
  });
}

type Props = { channel: Channel; onEdit: () => void; onLog: () => void };

/** A channel's row menu: test, delivery log, edit, pause, new secret, removal. */
export function ChannelActions({ channel, onEdit, onLog }: Props) {
  const test = useTestChannel();
  const patch = usePatchChannel();
  const rotate = useRotateSecret();
  const remove = useDeleteChannel();
  const [confirm, setConfirm] = useState<'rotate' | 'delete' | null>(null);
  const [secret, setSecret] = useState<string | null>(null);
  const { id, name } = channel;

  return (
    <div className="flex items-center justify-end gap-1">
      <Button
        variant="outline"
        size="sm"
        disabled={test.isPending}
        onClick={() =>
          test.mutate(id, { onSuccess: (res) => testSummary(name, res.attempts), onError: failed })
        }
      >
        Send test
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon" aria-label={`Actions for ${name}`}>
            <MoreHorizontal className="size-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={onLog}>Delivery log</DropdownMenuItem>
          <DropdownMenuItem onSelect={onEdit}>Edit</DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => patch.mutate({ id, enabled: !channel.enabled }, { onError: failed })}
          >
            {channel.enabled ? 'Pause' : 'Resume'}
          </DropdownMenuItem>
          {channel.kind === 'webhook' && (
            <DropdownMenuItem onSelect={() => setConfirm('rotate')}>
              New signing secret
            </DropdownMenuItem>
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={() => setConfirm('delete')}>
            Remove
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Confirm
        open={confirm === 'rotate'}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={`New signing secret for ${name}?`}
        description="The current secret stops working at once. Update the receiver with the new one."
        action="Make new secret"
        onConfirm={() =>
          rotate.mutate(id, { onSuccess: (res) => setSecret(res.secret ?? null), onError: failed })
        }
      />
      <Confirm
        open={confirm === 'delete'}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={`Remove ${name}?`}
        description="Deliveries still waiting for it are dropped, and its delivery log goes with it."
        action="Remove"
        onConfirm={() =>
          remove.mutate(id, { onSuccess: () => toast.success(`${name} removed`), onError: failed })
        }
      />
      <Dialog open={secret !== null} onOpenChange={(o) => !o && setSecret(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>New secret for {name}</DialogTitle>
          </DialogHeader>
          {secret && <SecretOnce title="Signing secret" secret={secret} />}
          <DialogFooter>
            <Button onClick={() => setSecret(null)}>Done</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
