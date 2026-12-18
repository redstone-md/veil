import type { ColumnDef } from '@tanstack/react-table';

import type { Group, User } from '@/shared/api/types';
import { UsageBar } from '@/shared/components/usage-bar';
import { UserStatusLabel } from '@/shared/components/user-status';
import { i18n } from '@/shared/i18n';
import { expiryNote, formatDate, formatNumber } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Checkbox } from '@/shared/ui/checkbox';

import { TagBadges } from './tag-badges';

/**
 * The users table's columns. Group names and the current time come from the
 * page; workspaceOf, given while the lists mix workspaces, adds their column.
 */
export function userColumns(
  groups: Map<string, string>,
  now: number,
  fleet: boolean,
  workspaceOf?: (id: string) => string,
): ColumnDef<User>[] {
  const t = i18n.getFixedT(null, 'users', 'col');
  const workspace: ColumnDef<User>[] = workspaceOf
    ? [{ id: 'workspace', header: t('workspace'), accessorFn: (u) => workspaceOf(u.workspace) }]
    : [];
  return [
    {
      id: 'select',
      header: ({ table }) => (
        <Checkbox
          aria-label={t('selectPage')}
          checked={
            table.getIsAllPageRowsSelected() ||
            (table.getIsSomePageRowsSelected() && 'indeterminate')
          }
          onCheckedChange={(v) => table.toggleAllPageRowsSelected(v === true)}
        />
      ),
      cell: ({ row }) => (
        <Checkbox
          aria-label={t('select', { name: row.original.name })}
          checked={row.getIsSelected()}
          onCheckedChange={(v) => row.toggleSelected(v === true)}
          onClick={(e) => e.stopPropagation()}
        />
      ),
      enableSorting: false,
    },
    {
      accessorKey: 'name',
      header: t('user'),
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
            {u.tags.length > 0 && <TagBadges tags={u.tags} />}
          </div>
        );
      },
    },
    ...workspace,
    {
      accessorKey: 'status',
      header: t('status'),
      cell: ({ row }) => <UserStatusLabel status={row.original.status} />,
    },
    {
      id: 'usage',
      header: t('traffic'),
      accessorFn: (u) => u.used_bytes,
      cell: ({ row }) => (
        <div className="w-48">
          <UsageBar used={row.original.used_bytes} limit={row.original.quota_bytes} />
        </div>
      ),
    },
    {
      accessorKey: 'devices',
      header: t('devices'),
      cell: ({ row }) => {
        const u = row.original;
        const limit = u.device_limit === null ? undefined : u.device_limit;
        return (
          <span className="tabular-nums">
            {limit
              ? t('devicesOf', { used: formatNumber(u.devices), limit: formatNumber(limit) })
              : formatNumber(u.devices)}
          </span>
        );
      },
    },
    {
      id: 'expires',
      header: t('expires'),
      accessorFn: (u) => u.expires_at ?? Number.MAX_SAFE_INTEGER,
      cell: ({ row }) => {
        const { expires_at: at, on_hold_days: hold } = row.original;
        if (hold !== undefined)
          return <span className="text-muted-foreground">{t('onHold', { count: hold })}</span>;
        if (at === undefined) return <span className="text-muted-foreground">{t('never')}</span>;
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
  'all',
  'active',
  'quota_exceeded',
  'expiring',
  'expired',
  'revoked',
  'on_hold',
] as const;

export type StatusFilter = (typeof STATUS_FILTERS)[number];

const WEEK = 7 * 86_400;

/** The page's filters, as read from the address; "all" turns one off. */
export type UserFilter = { status: StatusFilter; group: string; tag: string; query: string };

/** Whether a user passes the page's filters. The search matches name, ID prefix, tags and note. */
export function matches(u: User, f: UserFilter, now: number): boolean {
  if (f.status === 'expiring') {
    if (u.status !== 'active' || u.expires_at === undefined || u.expires_at - now > WEEK)
      return false;
  } else if (f.status !== 'all' && u.status !== f.status) {
    return false;
  }
  if (f.group !== 'all' && !u.groups.includes(f.group)) return false;
  if (f.tag !== 'all' && !u.tags.includes(f.tag)) return false;
  const q = f.query.trim().toLowerCase();
  return (
    !q ||
    u.name.toLowerCase().includes(q) ||
    u.id.startsWith(q) ||
    u.tags.some((t) => t.toLowerCase().includes(q)) ||
    u.note.toLowerCase().includes(q)
  );
}

/** Every tag in use, sorted, for the tag filter. */
export function allTags(users: User[]): string[] {
  return [...new Set(users.flatMap((u) => u.tags))].sort((a, b) => a.localeCompare(b));
}

export function groupNames(groups: Group[] | undefined): Map<string, string> {
  return new Map((groups ?? []).map((g) => [g.id, g.name]));
}
