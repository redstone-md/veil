import { useTranslation } from 'react-i18next';
import {
  getCoreRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  type RowSelectionState,
  useReactTable,
} from '@tanstack/react-table';
import { Download, Search, Upload } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useSearchParams } from 'react-router';

import { useMode } from '@/app/mode';
import { useCan } from '@/domains/access/api';
import { useGroups } from '@/domains/groups/api';
import { isJoined, useNodes } from '@/domains/nodes/api';
import { useWorkspaceChrome } from '@/domains/workspaces/api';
import { PageTitle } from '@/shared/components/page-title';
import { useClock } from '@/shared/lib/clock';
import { formatNumber } from '@/shared/lib/format';
import { oneOf } from '@/shared/lib/one-of';
import { useUi } from '@/shared/state/ui';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group';

import { exportUrl, useUsers } from './api';
import { BulkBar } from './components/bulk-bar';
import { allTags, groupNames, matches, STATUS_FILTERS, userColumns } from './components/columns';
import { ImportUsersDialog } from './components/import-users-dialog';
import { UserSheet } from './components/user-sheet';
import { UsersTable } from './components/users-table';

const PAGE_SIZE = 25;

/** Every user: filter, select many to act on, or open one. Filters live in the address, so a view can be shared. */
export function UsersPage() {
  const fleet = useMode() === 'fleet';
  const [params, setParams] = useSearchParams();
  const users = useUsers().data;
  const groupList = useGroups().data;
  const nodeList = useNodes().data;
  const now = useClock((s) => Math.floor(s / 60) * 60);
  const { t } = useTranslation('users');
  const open = useUi((s) => s.open);
  const [selection, setSelection] = useState<RowSelectionState>({});
  const [importing, setImporting] = useState(false);
  const can = useCan();

  const query = params.get('q') ?? '';
  // An unknown status in the address shows everyone, as no status does.
  const status = oneOf(STATUS_FILTERS, params.get('status')) ?? 'all';
  const group = params.get('group') ?? 'all';
  const tag = params.get('tag') ?? 'all';
  const openId = params.get('user') ?? undefined;
  const set = (key: string, value: string | undefined) =>
    setParams(
      (p) => {
        if (!value || value === 'all') p.delete(key);
        else p.set(key, value);
        return p;
      },
      { replace: true },
    );

  const groups = useMemo(() => groupList ?? [], [groupList]);
  const names = useMemo(() => groupNames(groups), [groups]);
  const nodeNames = useMemo(
    () => new Map((nodeList ?? []).filter(isJoined).map((n) => [n.id, n.name])),
    [nodeList],
  );
  const tags = useMemo(() => allTags(users ?? []), [users]);
  const data = useMemo(
    () => (users ?? []).filter((u) => matches(u, { status, group, tag, query }, now)),
    [users, status, group, tag, query, now],
  );
  const chrome = useWorkspaceChrome();
  const workspaceOf = chrome.mixed ? chrome.nameOf : undefined;
  const columns = useMemo(
    () => userColumns(names, now, fleet, workspaceOf),
    [names, now, fleet, workspaceOf],
  );
  const table = useReactTable({
    data,
    columns,
    getRowId: (u) => u.id,
    state: { rowSelection: selection },
    onRowSelectionChange: setSelection,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    initialState: { pagination: { pageSize: PAGE_SIZE } },
    autoResetPageIndex: true,
  });
  // Only what the filters show: a hidden user is never acted on unseen.
  const selected = data.filter((u) => selection[u.id]);

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title={t('page.title')}
        count={users ? formatNumber(users.length) : undefined}
        actions={
          <>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="outline">
                  <Download />
                  {t('page.export')}
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem asChild>
                  <a href={exportUrl('csv')} download>
                    CSV
                  </a>
                </DropdownMenuItem>
                <DropdownMenuItem asChild>
                  <a href={exportUrl('json')} download>
                    JSON
                  </a>
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
            {can('users:write') && (
              <>
                <Button variant="outline" onClick={() => setImporting(true)}>
                  <Upload />
                  {t('page.import')}
                </Button>
                <Button onClick={() => open('add-user')}>{t('page.add')}</Button>
              </>
            )}
          </>
        }
      />
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-full sm:w-72">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            aria-label={t('page.search')}
            placeholder={t('page.searchPlaceholder')}
            value={query}
            onChange={(e) => set('q', e.target.value)}
            className="pl-8"
          />
        </div>
        <ToggleGroup
          type="single"
          variant="outline"
          size="sm"
          value={status}
          onValueChange={(v) => set('status', v || 'all')}
        >
          {STATUS_FILTERS.map((f) => (
            <ToggleGroupItem key={f} value={f}>
              {t(`filter.${f}`)}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
        {fleet && groups.length > 0 && (
          <Select value={group} onValueChange={(v) => set('group', v)}>
            <SelectTrigger size="sm" aria-label={t('page.group')} className="w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('page.allGroups')}</SelectItem>
              {groups.map((g) => (
                <SelectItem key={g.id} value={g.id}>
                  {g.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
        {tags.length > 0 && (
          <Select value={tag} onValueChange={(v) => set('tag', v)}>
            <SelectTrigger size="sm" aria-label={t('page.tag')} className="w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('page.allTags')}</SelectItem>
              {tags.map((tag) => (
                <SelectItem key={tag} value={tag}>
                  {tag}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </div>
      {selected.length > 0 && can('users:billing') && (
        <BulkBar
          selected={selected}
          groups={groups}
          fleet={fleet}
          now={now}
          onApplied={(ids) =>
            setSelection((s) =>
              Object.fromEntries(Object.entries(s).filter(([id]) => !ids.includes(id))),
            )
          }
          onClear={() => setSelection({})}
        />
      )}
      <UsersTable table={table} openId={openId} onOpen={(id) => set('user', id)} />
      <UserSheet
        user={users?.find((u) => u.id === openId)}
        groups={groups}
        nodeNames={nodeNames}
        fleet={fleet}
        onClose={() => set('user', undefined)}
      />
      <ImportUsersDialog open={importing} onOpenChange={setImporting} />
    </div>
  );
}
