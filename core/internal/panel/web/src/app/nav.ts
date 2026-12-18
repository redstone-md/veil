import { useQuery } from '@tanstack/react-query';
import {
  LayoutDashboard,
  type LucideIcon,
  Server,
  Settings,
  ShieldCheck,
  Users,
} from 'lucide-react';

import { useMe } from '@/domains/access/api';
import { isJoined, useNodes } from '@/domains/nodes/api';
import { api } from '@/shared/api/client';
import { KEYS } from '@/shared/api/keys';
import { i18n } from '@/shared/i18n';
import { formatNumber } from '@/shared/lib/format';

import {
  type AccessFacts,
  opens,
  type PageRoute,
  ROUTES,
  SECTIONS,
  type Section,
  useAccess,
} from './routes';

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
  id: Section;
  label: string;
  icon: LucideIcon;
  links: NavLink[];
  /** Set when one of the links needs attention; the rail shows a dot. */
  alert?: Tone;
};

const ICONS: Record<Section, LucideIcon> = {
  overview: LayoutDashboard,
  users: Users,
  nodes: Server,
  settings: Settings,
  organization: ShieldCheck,
};

function count(n: number | undefined): string | undefined {
  return n === undefined ? undefined : formatNumber(n);
}

/** What the navigation depends on besides the routes. */
type NavFacts = AccessFacts & {
  users?: number;
  nodes?: number;
  /** Joined nodes that are offline. */
  down: number;
  /** How many workspaces the admin sees. */
  workspaces: number;
};

/**
 * The navigation: sections in the rail, the pages of each in the second
 * column. It lists the routes the admin may open now, with live counts; a
 * single server's Nodes section reads Server › Status, and Workspaces stays
 * out of the sidebar until the panel is a fleet or has a second workspace.
 */
export function buildNav(routes: readonly PageRoute[], f: NavFacts): NavCategory[] {
  const t = i18n.getFixedT(null, 'nav');
  const tone: Tone | undefined = f.down > 0 ? 'bad' : undefined;
  // What the live figures add to a page's link.
  const live: Partial<Record<string, Partial<NavLink>>> = {
    '/users': { badge: count(f.users) },
    '/nodes': f.fleet
      ? { tone, badge: f.down > 0 ? t('badge.down', { count: f.down }) : count(f.nodes) }
      : { tone, label: t('status'), badge: f.down > 0 ? t('badge.serverDown') : undefined },
    '/workspaces': { quiet: !f.fleet && f.workspaces <= 1 },
  };
  const open = routes.filter((r) => opens(r, f));
  return SECTIONS.map((id) => ({
    id,
    label: id === 'nodes' && !f.fleet ? t('server') : t(id),
    icon: ICONS[id],
    alert: id === 'nodes' ? tone : undefined,
    links: open
      .filter((r) => r.section === id)
      .map((r) => ({ to: r.path, label: t(r.label), ...live[r.path] })),
  }));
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
  const access = useAccess();
  const users = useUserCount(access.can('users:read'));
  const nodes = useNodes().data?.filter(isJoined);
  const me = useMe().data;
  return buildNav(ROUTES, {
    ...access,
    users,
    nodes: nodes?.length,
    down: nodes?.filter((n) => n.state === 'offline').length ?? 0,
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
