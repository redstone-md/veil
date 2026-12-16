import { toast } from 'sonner';

import type { Group, User } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';

import { useDeleteUsers, usePatchUsers } from '../api';

const MONTH = 30 * 86_400;

/** Thirty days from the later of now and the current expiry, so extending never shortens. */
export function extended(u: User, now: number): number {
  return Math.max(now, u.expires_at ?? now) + MONTH;
}

type Props = { selected: User[]; groups: Group[]; fleet: boolean; now: number; onDone: () => void };

/** Actions on every selected user at once. */
export function BulkBar({ selected, groups, fleet, now, onDone }: Props) {
  const patch = usePatchUsers();
  const remove = useDeleteUsers();
  const n = selected.length;
  const busy = patch.isPending || remove.isPending;

  const apply = (label: string, patches: Parameters<typeof patch.mutate>[0]) =>
    patch.mutate(patches, {
      onSuccess: () => {
        toast.success(`${label}: ${n} users`);
        onDone();
      },
      onError: (e) => toast.error(e.message),
    });

  return (
    <div
      role="toolbar"
      aria-label="Selected users"
      className="flex flex-wrap items-center gap-2 rounded-md border border-primary/60 bg-primary/10 px-3 py-2"
    >
      <span className="mr-1 text-sm font-medium tabular-nums">{n} selected</span>
      <Button
        size="sm"
        variant="outline"
        disabled={busy}
        onClick={() =>
          apply(
            'Extended by 30 days',
            selected.map((u) => ({ id: u.id, expires_at: extended(u, now) })),
          )
        }
      >
        Extend 30 days
      </Button>
      {fleet && groups.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button size="sm" variant="outline" disabled={busy}>
              Move to group
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuLabel>Only this group</DropdownMenuLabel>
            {groups.map((g) => (
              <DropdownMenuItem
                key={g.id}
                onSelect={() =>
                  apply(
                    `Moved to ${g.name}`,
                    selected.map((u) => ({ id: u.id, groups: [g.id] })),
                  )
                }
              >
                {g.name}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      <Button
        size="sm"
        variant="outline"
        disabled={busy}
        onClick={() =>
          apply(
            'Enabled',
            selected.map((u) => ({ id: u.id, status: 'active' as const })),
          )
        }
      >
        Enable
      </Button>
      <Button
        size="sm"
        variant="outline"
        disabled={busy}
        onClick={() =>
          apply(
            'Disabled',
            selected.map((u) => ({ id: u.id, status: 'revoked' as const })),
          )
        }
      >
        Disable
      </Button>
      <Confirm
        trigger={
          <Button size="sm" variant="outline" className="text-destructive" disabled={busy}>
            Delete
          </Button>
        }
        title={`Delete ${n} users?`}
        description="Their links stop working at once. This cannot be undone."
        action="Delete"
        onConfirm={() =>
          remove.mutate(
            selected.map((u) => u.id),
            {
              onSuccess: () => {
                toast.success(`Deleted ${n} users`);
                onDone();
              },
              onError: (e) => toast.error(e.message),
            },
          )
        }
      />
      <Button size="sm" variant="ghost" className="ml-auto" onClick={onDone}>
        Clear
      </Button>
    </div>
  );
}
