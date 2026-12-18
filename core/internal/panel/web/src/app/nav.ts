import {
  LayoutDashboard,
  type LucideIcon,
  Server,
  Settings,
  ShieldCheck,
  Users,
} from 'lucide-react';

import { useQuery } from '@tanstack/react-query';

import { useCan, useMe } from '@/domains/access/api';
import { isJoined, useNodes } from '@/domains/nodes/api';
import { api } from '@/shared/api/client';
import { KEYS } from '@/shared/api/keys';
import type { Permission } from '@/shared/api/types';
import { i18n } from '@/shared/i18n';
import { formatNumber } from '@/shared/lib/format';

import { type Mode, useMode } from './mode';

export type Tone = 'warn' | 'bad';

export type NavLink = {
  label: string;
  to: string;
  /** A count or a short status shown at the end of the row. */
  badge?: string;
  tone?: Tone;
  /** Left out of the sidebar until the panel grows into it; the palette and breadcrumbs still know it. */
  quiet?: boolean;
};

export type NavCategory = {
  id: string;
  label: string;
  icon: LucideIcon;
  links: NavLink[];
  /** Set when one of the links needs attention; the rail shows a dot. */
  alert?: Tone;
};

function count(n: number | undefined): string | undefined {
  return n === undefined ? undefined : formatNumber(n);
}

/** What the navigation depends on. */
type NavFacts = {
  mode: Mode;
  users?: number;
  nodes?: number;
  /** Joined nodes that are offline. */
  down: number;
  can: (perm: Permission) => boolean;
  workspaceAdmin: boolean;
  /** How many workspaces the admin sees. */
  workspaces: number;
};

/**
 * The navigation: categories in the rail, their pages in the second column.
 * Only pages the panel serves are listed; fleet-only pages (groups, the node
 * list) appear once a second node joins, and Workspaces once the panel is a
 * fleet or has a second workspace. Organization pages appear for the admins
 * whose role may use them; Roles is open to everyone.
 */
export function buildNav({
  mode,
  users,
  nodes,
  down,
  can,
  workspaceAdmin,
  workspaces,
}: NavFacts): NavCategory[] {
  const fleet = mode === 'fleet';
  const t = i18n.getFixedT(null, 'nav');
  const downBadge = down > 0 ? t('badge.down', { count: down }) : count(nodes);
  return [
    {
      id: 'overview',
      label: t('overview'),
      icon: LayoutDashboard,
      links: [{ label: t('dashboard'), to: '/' }],
    },
    {
      id: 'users',
      label: t('users'),
      icon: Users,
      links: [
        { label: t('allUsers'), to: '/users', badge: count(users) },
        ...(fleet ? [{ label: t('groups'), to: '/groups' }] : []),
      ],
    },
    {
      id: 'nodes',
      label: fleet ? t('nodes') : t('server'),
      icon: Server,
      alert: down > 0 ? 'bad' : undefined,
      links: [
        fleet
          ? {
              label: t('allNodes'),
              to: '/nodes',
              badge: downBadge,
              tone: down > 0 ? 'bad' : undefined,
            }
          : {
              label: t('status'),
              to: '/nodes',
              tone: down > 0 ? 'bad' : undefined,
              badge: down > 0 ? t('badge.serverDown') : undefined,
            },
        // Node profiles are panel infrastructure; a workspace admin only sees nodes.
        ...(fleet && !workspaceAdmin ? [{ label: t('profiles'), to: '/node-profiles' }] : []),
      ],
    },
    {
      id: 'settings',
      label: t('settings'),
      icon: Settings,
      links: [
        { label: t('defaults'), to: '/settings' },
        ...(can('notifications:manage')
          ? [{ label: t('notifications'), to: '/notifications' }]
          : []),
        ...(can('owners:manage') && !workspaceAdmin
          ? [{ label: t('signIn'), to: '/sign-in' }]
          : []),
        { label: t('account'), to: '/account' },
      ],
    },
    {
      id: 'organization',
      label: t('organization'),
      icon: ShieldCheck,
      links: [
        ...(can('admins:manage') ? [{ label: t('admins'), to: '/admins' }] : []),
        ...(can('workspaces:manage')
          ? [{ label: t('workspaces'), to: '/workspaces', quiet: !fleet && workspaces <= 1 }]
          : []),
        ...(can('tokens:manage') ? [{ label: t('apiTokens'), to: '/api-tokens' }] : []),
        ...(can('audit:read') ? [{ label: t('audit'), to: '/audit' }] : []),
        { label: t('roles'), to: '/roles' },
      ],
    },
  ];
}

/**
 * How many users the admin sees, without listing them. Under the users key,
 * so user writes refresh it; not polled.
 */
function useUserCount(enabled: boolean): number | undefined {
  return useQuery({
    queryKey: [...KEYS.users, 'count'],
    queryFn: () => api<{ total: number }>('/api/users/count'),
    select: (c) => c.total,
    enabled,
  }).data;
}

/** The navigation with live counts. */
export function useNav(): NavCategory[] {
  const mode = useMode();
  const can = useCan();
  const users = useUserCount(can('users:read'));
  const nodes = useNodes().data?.filter(isJoined);
  const me = useMe().data;
  return buildNav({
    mode,
    users,
    nodes: nodes?.length,
    down: nodes?.filter((n) => n.state === 'offline').length ?? 0,
    can,
    workspaceAdmin: me?.workspace_admin ?? false,
    workspaces: me?.workspaces.length ?? 0,
  });
}

/** The category and page a path belongs to. */
export function locate(
  nav: NavCategory[],
  path: string,
): { category: NavCategory; link: NavLink } | undefined {
  for (const category of nav) {
    const link = category.links.find((l) => l.to === path);
    if (link) return { category, link };
  }
  return undefined;
}
