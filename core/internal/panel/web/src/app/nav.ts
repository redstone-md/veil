import {
  LayoutDashboard,
  type LucideIcon,
  Server,
  Settings,
  ShieldCheck,
  Users,
} from 'lucide-react';

import { useCan, useMe } from '@/domains/access/api';
import { isJoined, useNodes } from '@/domains/nodes/api';
import { useUsers } from '@/domains/users/api';
import type { Permission } from '@/shared/api/types';

import { type Mode, useMode } from './mode';

export type Tone = 'warn' | 'bad';

export type NavLink = {
  label: string;
  to: string;
  /** A count or a short status shown at the end of the row. */
  badge?: string;
  tone?: Tone;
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
  return n === undefined ? undefined : n.toLocaleString('en-US');
}

/**
 * The navigation: categories in the rail, their pages in the second column.
 * Only pages the panel serves are listed; fleet-only pages (groups, the node
 * list) appear once a second node joins. Organization pages appear for the
 * admins whose role may use them; Roles is open to everyone.
 */
export function buildNav(
  mode: Mode,
  users?: number,
  nodes?: number,
  down = 0,
  can: (perm: Permission) => boolean = () => false,
  workspaceAdmin = false,
): NavCategory[] {
  const fleet = mode === 'fleet';
  const downBadge = down > 0 ? `${down} down` : count(nodes);
  return [
    {
      id: 'overview',
      label: 'Overview',
      icon: LayoutDashboard,
      links: [{ label: 'Dashboard', to: '/' }],
    },
    {
      id: 'users',
      label: 'Users',
      icon: Users,
      links: [
        { label: 'All users', to: '/users', badge: count(users) },
        ...(fleet ? [{ label: 'Groups', to: '/groups' }] : []),
      ],
    },
    {
      id: 'nodes',
      label: fleet ? 'Nodes' : 'Server',
      icon: Server,
      alert: down > 0 ? 'bad' : undefined,
      links: [
        fleet
          ? {
              label: 'All nodes',
              to: '/nodes',
              badge: downBadge,
              tone: down > 0 ? 'bad' : undefined,
            }
          : {
              label: 'Status',
              to: '/nodes',
              tone: down > 0 ? 'bad' : undefined,
              badge: down > 0 ? 'down' : undefined,
            },
        // Node profiles are panel infrastructure; a workspace admin only sees nodes.
        ...(fleet && !workspaceAdmin ? [{ label: 'Profiles', to: '/node-profiles' }] : []),
      ],
    },
    {
      id: 'settings',
      label: 'Settings',
      icon: Settings,
      links: [
        { label: 'Defaults', to: '/settings' },
        ...(can('notifications:manage') ? [{ label: 'Notifications', to: '/notifications' }] : []),
        ...(can('owners:manage') && !workspaceAdmin ? [{ label: 'Sign-in', to: '/sign-in' }] : []),
        { label: 'Your account', to: '/account' },
      ],
    },
    {
      id: 'organization',
      label: 'Organization',
      icon: ShieldCheck,
      links: [
        ...(can('admins:manage') ? [{ label: 'Admins', to: '/admins' }] : []),
        ...(can('workspaces:manage') ? [{ label: 'Workspaces', to: '/workspaces' }] : []),
        ...(can('tokens:manage') ? [{ label: 'API tokens', to: '/api-tokens' }] : []),
        ...(can('audit:read') ? [{ label: 'Audit log', to: '/audit' }] : []),
        { label: 'Roles', to: '/roles' },
      ],
    },
  ];
}

/** The navigation with live counts. */
export function useNav(): NavCategory[] {
  const mode = useMode();
  const users = useUsers().data;
  const nodes = useNodes().data?.filter(isJoined);
  const can = useCan();
  const down = nodes?.filter((n) => n.state === 'offline').length ?? 0;
  const workspaceAdmin = useMe().data?.workspace_admin ?? false;
  return buildNav(mode, users?.length, nodes?.length, down, can, workspaceAdmin);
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
