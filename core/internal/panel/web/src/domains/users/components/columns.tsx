import type { ColumnDef } from '@tanstack/react-table';

import type { Group, User } from '@/shared/api/types';
import { UsageBar } from '@/shared/components/usage-bar';
import { UserStatusLabel } from '@/shared/components/user-status';
import { expiryNote, formatDate } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Checkbox } from '@/shared/ui/checkbox';

/** The users table's columns. Group names and the current time come from the page. */
export function userColumns(
  groups: Map<string, string>,
  now: number,
  fleet: boolean,
): ColumnDef<User>[] {
  return [
    {
      id: 'select',
      header: ({ table }) => (
        <Checkbox
          aria-label="Select all on this page"
          checked={
            table.getIsAllPageRowsSelected() ||
            (table.getIsSomePageRowsSelected() && 'indeterminate')
          }
          onCheckedChange={(v) => table.toggleAllPageRowsSelected(v === true)}
        />
      ),
      cell: ({ row }) => (
        <Checkbox
          aria-label={`Select ${row.original.name}`}
          checked={row.getIsSelected()}
          onCheckedChange={(v) => row.toggleSelected(v === true)}
          onClick={(e) => e.stopPropagation()}
        />
      ),
      enableSorting: false,
    },
    {
      accessorKey: 'name',
      header: 'User',
      cell: ({ row }) => {
        const u = row.original;
        const names = u.groups.map((g) => groups.get(g) ?? g).join(', ');
        return (
          <div className="grid gap-0.5">
            <span className="font-mono">{u.name}</span>
            <span className="font-mono text-[11px] text-muted-foreground">
              {u.id.slice(0, 8)}
              {fleet && names && ` · ${names}`}
            </span>
          </div>
        );
      },
    },
    {
      accessorKey: 'status',
      header: 'Status',
      cell: ({ row }) => <UserStatusLabel status={row.original.status} />,
    },
    {
      id: 'usage',
      header: 'Traffic this month',
      accessorFn: (u) => u.used_bytes,
      cell: ({ row }) => (
        <div className="w-48">
          <UsageBar used={row.original.used_bytes} limit={row.original.quota_bytes} />
        </div>
      ),
    },
    {
      accessorKey: 'devices',
      header: 'Devices',
      cell: ({ row }) => {
        const u = row.original;
        const limit = u.device_limit === null ? undefined : u.device_limit;
        return (
          <span className="tabular-nums">{limit ? `${u.devices} of ${limit}` : u.devices}</span>
        );
      },
    },
    {
      id: 'expires',
      header: 'Expires',
      accessorFn: (u) => u.expires_at ?? Number.MAX_SAFE_INTEGER,
      cell: ({ row }) => {
        const at = row.original.expires_at;
        if (at === undefined) return <span className="text-muted-foreground">Never</span>;
        const note = expiryNote(at, now);
        return (
          <div className="grid gap-0.5">
            <span className="tabular-nums">{formatDate(at)}</span>
            {note && (
              <span
                className={cn(
                  'text-[11px]',
                  note.tone === 'bad' ? 'text-destructive' : 'text-chart-3',
                )}
              >
                {note.text}
              </span>
            )}
          </div>
        );
      },
    },
  ];
}

/** The status filter's choices; "expiring" is active users ending within a week. */
export const STATUS_FILTERS = [
  { value: 'all', label: 'All' },
  { value: 'active', label: 'Active' },
  { value: 'quota_exceeded', label: 'Limited' },
  { value: 'expiring', label: 'Expiring' },
  { value: 'expired', label: 'Expired' },
  { value: 'revoked', label: 'Disabled' },
] as const;

export type StatusFilter = (typeof STATUS_FILTERS)[number]['value'];

const WEEK = 7 * 86_400;

/** Whether a user passes the page's filters. */
export function matches(
  u: User,
  status: StatusFilter,
  group: string,
  query: string,
  now: number,
): boolean {
  if (status === 'expiring') {
    if (u.status !== 'active' || u.expires_at === undefined || u.expires_at - now > WEEK)
      return false;
  } else if (status !== 'all' && u.status !== status) {
    return false;
  }
  if (group !== 'all' && !u.groups.includes(group)) return false;
  const q = query.trim().toLowerCase();
  return !q || u.name.toLowerCase().includes(q) || u.id.startsWith(q);
}

export function groupNames(groups: Group[] | undefined): Map<string, string> {
  return new Map((groups ?? []).map((g) => [g.id, g.name]));
}
