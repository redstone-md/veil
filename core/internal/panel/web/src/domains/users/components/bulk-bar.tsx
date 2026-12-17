import { useState } from 'react';
import { toast } from 'sonner';

import { useCan } from '@/domains/access/api';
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
import { Input } from '@/shared/ui/input';
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover';

import { useDeleteUsers, usePatchUsers, useResetUsage } from '../api';

const MONTH = 30 * 86_400;

/** Thirty days from the later of now and the current expiry, so extending never shortens. */
export function extended(u: User, now: number): number {
  return Math.max(now, u.expires_at ?? now) + MONTH;
}

/** Extends a user by 30 days: their expiry, or the days an on-hold user gets from the first connection. */
function extendPatch(u: User, now: number) {
  return u.on_hold_days !== undefined
    ? { id: u.id, on_hold_days: u.on_hold_days + 30 }
    : { id: u.id, expires_at: extended(u, now) };
}

/** The user's tags with tag added, unless they have it already (in any case). */
function withTag(u: User, tag: string): string[] {
  const has = u.tags.some((t) => t.toLowerCase() === tag.toLowerCase());
  return has ? u.tags : [...u.tags, tag];
}

type Props = { selected: User[]; groups: Group[]; fleet: boolean; now: number; onDone: () => void };

/** Actions on every selected user at once. */
export function BulkBar({ selected, groups: all, fleet, now, onDone }: Props) {
  // Users join only groups of their own workspace, so only groups of the
  // one workspace every selected user is in are offered.
  const groups = all.filter((g) => selected.every((u) => u.workspace === g.workspace));
  const patch = usePatchUsers();
  const remove = useDeleteUsers();
  const resetUsage = useResetUsage();
  const [tag, setTag] = useState('');
  const can = useCan();
  const write = can('users:write');
  const billing = can('users:billing');
  const n = selected.length;
  const busy = patch.isPending || remove.isPending || resetUsage.isPending;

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
      {billing && (
        <>
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() =>
              apply(
                'Extended by 30 days',
                selected.map((u) => extendPatch(u, now)),
              )
            }
          >
            Extend 30 days
          </Button>
        </>
      )}
      {write && fleet && groups.length > 0 && (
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
      {write && (
        <>
          <Popover>
            <PopoverTrigger asChild>
              <Button size="sm" variant="outline" disabled={busy}>
                Add tag
              </Button>
            </PopoverTrigger>
            <PopoverContent className="w-64">
              <form
                className="flex gap-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  const t = tag.trim();
                  if (!t) return;
                  apply(
                    `Tagged ${t}`,
                    selected.map((u) => ({ id: u.id, tags: withTag(u, t) })),
                  );
                  setTag('');
                }}
              >
                <Input
                  aria-label="Tag"
                  value={tag}
                  maxLength={32}
                  onChange={(e) => setTag(e.target.value)}
                  autoFocus
                />
                <Button type="submit" size="sm">
                  Add
                </Button>
              </form>
            </PopoverContent>
          </Popover>
        </>
      )}
      {billing && (
        <>
          <Confirm
            trigger={
              <Button size="sm" variant="outline" disabled={busy}>
                Reset traffic
              </Button>
            }
            title={`Reset traffic of ${n} users?`}
            description="Their traffic goes back to zero and a new period starts now."
            action="Reset traffic"
            onConfirm={() =>
              resetUsage.mutate(
                selected.map((u) => u.id),
                {
                  onSuccess: () => {
                    toast.success(`Traffic reset: ${n} users`);
                    onDone();
                  },
                  onError: (e) => toast.error(e.message),
                },
              )
            }
          />
        </>
      )}
      {write && (
        <>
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
        </>
      )}
      {can('users:delete') && (
        <>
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
        </>
      )}
      <Button size="sm" variant="ghost" className="ml-auto" onClick={onDone}>
        Clear
      </Button>
    </div>
  );
}
