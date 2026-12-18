import { useTranslation } from 'react-i18next';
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

import { useDeleteUsers, usePatchUsers, useResetUsages, type UserResult } from '../api';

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

type Props = {
  selected: User[];
  groups: Group[];
  fleet: boolean;
  now: number;
  /** The users an action reached; they leave the selection, the refused stay for another try. */
  onApplied: (ids: string[]) => void;
  onClear: () => void;
};

/** Actions on every selected user at once. */
export function BulkBar({ selected, groups: all, fleet, now, onApplied, onClear }: Props) {
  // Users join only groups of their own workspace, so only groups of the
  // one workspace every selected user is in are offered.
  const groups = all.filter((g) => selected.every((u) => u.workspace === g.workspace));
  const { t } = useTranslation(['users', 'common']);
  const patch = usePatchUsers();
  const remove = useDeleteUsers();
  const resetUsage = useResetUsages();
  const [tag, setTag] = useState('');
  const can = useCan();
  const write = can('users:write');
  const billing = can('users:billing');
  const n = selected.length;
  const busy = patch.isPending || remove.isPending || resetUsage.isPending;
  const names = new Map(selected.map((u) => [u.id, u.name]));

  /**
   * Says how many users an action reached and which refused it, and why. It
   * waits on the write itself, not on an onSuccess of this bar: the action
   * can take every selected user out of the filter, and the bar with them.
   */
  const report = (label: string, write: Promise<UserResult[]>) =>
    void write.then((results) => {
      const refused = results.filter((r) => r.error !== undefined);
      const reached = results.filter((r) => r.error === undefined).map((r) => r.id);
      if (reached.length > 0) toast.success(t('bulk.done', { label, count: reached.length }));
      if (refused.length > 0) {
        toast.error(t('bulk.refused', { label, count: refused.length }), {
          description: refused.map((r) => `${names.get(r.id) ?? r.id}: ${r.error}`).join('\n'),
        });
      }
      onApplied(reached);
    });

  const apply = (label: string, patches: Parameters<typeof patch.mutateAsync>[0]) =>
    report(label, patch.mutateAsync(patches));

  return (
    <div
      role="toolbar"
      aria-label={t('bulk.toolbar')}
      className="flex flex-wrap items-center gap-2 rounded-md border border-primary/60 bg-primary/10 px-3 py-2"
    >
      <span className="mr-1 text-sm font-medium tabular-nums">
        {t('bulk.selected', { count: n })}
      </span>
      {billing && (
        <>
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() =>
              apply(
                t('bulk.extended'),
                selected.map((u) => extendPatch(u, now)),
              )
            }
          >
            {t('bulk.extend')}
          </Button>
        </>
      )}
      {write && fleet && groups.length > 0 && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button size="sm" variant="outline" disabled={busy}>
              {t('bulk.move')}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuLabel>{t('bulk.onlyGroup')}</DropdownMenuLabel>
            {groups.map((g) => (
              <DropdownMenuItem
                key={g.id}
                onSelect={() =>
                  apply(
                    t('bulk.moved', { group: g.name }),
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
                {t('bulk.addTag')}
              </Button>
            </PopoverTrigger>
            <PopoverContent className="w-64">
              <form
                className="flex gap-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  const name = tag.trim();
                  if (!name) return;
                  apply(
                    t('bulk.tagged', { tag: name }),
                    selected.map((u) => ({ id: u.id, tags: withTag(u, name) })),
                  );
                  setTag('');
                }}
              >
                <Input
                  aria-label={t('page.tag')}
                  value={tag}
                  maxLength={32}
                  onChange={(e) => setTag(e.target.value)}
                  autoFocus
                />
                <Button type="submit" size="sm">
                  {t('bulk.add')}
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
                {t('bulk.reset')}
              </Button>
            }
            title={t('bulk.resetTitle', { count: n })}
            description={t('bulk.resetDescription')}
            action={t('bulk.reset')}
            onConfirm={() =>
              report(t('bulk.resetDone'), resetUsage.mutateAsync(selected.map((u) => u.id)))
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
                t('bulk.enabled'),
                selected.map((u) => ({ id: u.id, status: 'active' as const })),
              )
            }
          >
            {t('bulk.enable')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() =>
              apply(
                t('bulk.disabled'),
                selected.map((u) => ({ id: u.id, status: 'revoked' as const })),
              )
            }
          >
            {t('bulk.disable')}
          </Button>
        </>
      )}
      {can('users:delete') && (
        <>
          <Confirm
            trigger={
              <Button size="sm" variant="outline" className="text-destructive" disabled={busy}>
                {t('common:delete')}
              </Button>
            }
            title={t('bulk.deleteTitle', { count: n })}
            description={t('bulk.deleteDescription')}
            action={t('common:delete')}
            onConfirm={() =>
              report(t('bulk.deleted'), remove.mutateAsync(selected.map((u) => u.id)))
            }
          />
        </>
      )}
      <Button size="sm" variant="ghost" className="ml-auto" onClick={onClear}>
        {t('bulk.clear')}
      </Button>
    </div>
  );
}
