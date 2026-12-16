import {
  getCoreRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  type RowSelectionState,
  useReactTable,
} from '@tanstack/react-table';
import { Search } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useSearchParams } from 'react-router';

import { useMode } from '@/app/mode';
import { useGroups } from '@/domains/groups/api';
import { isJoined, useNodes } from '@/domains/nodes/api';
import { PageTitle } from '@/shared/components/page-title';
import { useClock } from '@/shared/lib/clock';
import { useUi } from '@/shared/state/ui';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group';

import { useUsers } from './api';
import { BulkBar } from './components/bulk-bar';
import {
  groupNames,
  matches,
  STATUS_FILTERS,
  type StatusFilter,
  userColumns,
} from './components/columns';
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
  const now = useClock((t) => Math.floor(t / 60) * 60);
  const open = useUi((s) => s.open);
  const [selection, setSelection] = useState<RowSelectionState>({});

  const query = params.get('q') ?? '';
  const status = (params.get('status') ?? 'all') as StatusFilter;
  const group = params.get('group') ?? 'all';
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
  const data = useMemo(
    () => (users ?? []).filter((u) => matches(u, status, group, query, now)),
    [users, status, group, query, now],
  );
  const columns = useMemo(() => userColumns(names, now, fleet), [names, now, fleet]);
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
  const selected = (users ?? []).filter((u) => selection[u.id]);

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title="Users"
        count={users ? users.length.toLocaleString('en-US') : undefined}
        actions={<Button onClick={() => open('add-user')}>Add user</Button>}
      />
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-full sm:w-72">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            aria-label="Search users"
            placeholder="Name or ID"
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
            <ToggleGroupItem key={f.value} value={f.value}>
              {f.label}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
        {fleet && groups.length > 0 && (
          <Select value={group} onValueChange={(v) => set('group', v)}>
            <SelectTrigger size="sm" aria-label="Group" className="w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All groups</SelectItem>
              {groups.map((g) => (
                <SelectItem key={g.id} value={g.id}>
                  {g.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </div>
      {selected.length > 0 && (
        <BulkBar
          selected={selected}
          groups={groups}
          fleet={fleet}
          now={now}
          onDone={() => setSelection({})}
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
    </div>
  );
}
