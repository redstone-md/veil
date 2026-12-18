import { useTranslation } from 'react-i18next';
import { useState } from 'react';

import { useCan } from '@/shared/api/me';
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

import { useUserActions } from './user-actions';

/** The days Extend adds, as its label says. */
const EXTEND_DAYS = 30;

type Props = {
  selected: User[];
  groups: Group[];
  fleet: boolean;
  /** The users an action reached; they leave the selection, the refused stay for another try. */
  onApplied: (ids: string[]) => void;
  onClear: () => void;
};

/** Actions on every selected user at once. */
export function BulkBar({ selected, groups: all, fleet, onApplied, onClear }: Props) {
  // Users join only groups of their own workspace, so only groups of the
  // one workspace every selected user is in are offered.
  const groups = all.filter((g) => selected.every((u) => u.workspace === g.workspace));
  const { t } = useTranslation(['users', 'common']);
  const actions = useUserActions();
  const [tag, setTag] = useState('');
  const can = useCan();
  const write = can('users:write');
  const billing = can('users:billing');
  const n = selected.length;
  const busy = actions.busy;
  const applied = (reached: Promise<string[]>) => void reached.then(onApplied);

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
            onClick={() => applied(actions.extend(t('bulk.extended'), selected, EXTEND_DAYS))}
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
                  applied(
                    actions.apply(t('bulk.moved', { group: g.name }), selected, { groups: [g.id] }),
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
                  applied(actions.addTag(t('bulk.tagged', { tag: name }), selected, name));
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
            onConfirm={() => applied(actions.resetUsage(selected))}
          />
        </>
      )}
      {write && (
        <>
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => applied(actions.setStatus(selected, 'active'))}
          >
            {t('bulk.enable')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => applied(actions.setStatus(selected, 'revoked'))}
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
            onConfirm={() => applied(actions.remove(selected))}
          />
        </>
      )}
      <Button size="sm" variant="ghost" className="ml-auto" onClick={onClear}>
        {t('bulk.clear')}
      </Button>
    </div>
  );
}
