import { type ComponentType, lazy, type LazyExoticComponent } from 'react';

import { useMode } from '@/domains/nodes/mode';
import type en from '@/locales/en';
import { useCan, useMe } from '@/shared/api/me';
import type { Permission } from '@/shared/api/types';

// Pages load on first visit: the overview's chart library alone outweighs the shell.
const OverviewPage = lazy(() =>
  import('@/domains/overview/overview-page').then((m) => ({ default: m.OverviewPage })),
);
const UsersPage = lazy(() =>
  import('@/domains/users/users-page').then((m) => ({ default: m.UsersPage })),
);
const GroupsPage = lazy(() =>
  import('@/domains/groups/groups-page').then((m) => ({ default: m.GroupsPage })),
);
const NodesPage = lazy(() =>
  import('@/domains/nodes/nodes-page').then((m) => ({ default: m.NodesPage })),
);
const ProfilesPage = lazy(() =>
  import('@/domains/nodes/profiles/profiles-page').then((m) => ({ default: m.ProfilesPage })),
);
const SettingsPage = lazy(() =>
  import('@/domains/settings/settings-page').then((m) => ({ default: m.SettingsPage })),
);
const NotificationsPage = lazy(() =>
  import('@/domains/notifications/notifications-page').then((m) => ({
    default: m.NotificationsPage,
  })),
);
const SignInSettingsPage = lazy(() =>
  import('@/domains/account/signin-settings-page').then((m) => ({ default: m.SignInSettingsPage })),
);
const AccountPage = lazy(() =>
  import('@/domains/account/account-page').then((m) => ({ default: m.AccountPage })),
);
const AdminsPage = lazy(() =>
  import('@/domains/access/admins-page').then((m) => ({ default: m.AdminsPage })),
);
const WorkspacesPage = lazy(() =>
  import('@/domains/workspaces/workspaces-page').then((m) => ({ default: m.WorkspacesPage })),
);
const TokensPage = lazy(() =>
  import('@/domains/access/tokens-page').then((m) => ({ default: m.TokensPage })),
);
const AuditPage = lazy(() =>
  import('@/domains/audit/audit-page').then((m) => ({ default: m.AuditPage })),
);
const RolesPage = lazy(() =>
  import('@/domains/access/roles-page').then((m) => ({ default: m.RolesPage })),
);

/** A sidebar section, in the rail's order; each is also its label's key. */
export const SECTIONS = ['overview', 'users', 'nodes', 'settings', 'organization'] as const;
export type Section = (typeof SECTIONS)[number];

type NavText = (typeof en)['nav'];
/** A plain text of the `nav` namespace, such as a page's name. */
type NavLabel = { [K in keyof NavText]: NavText[K] extends string ? K : never }[keyof NavText];

/** Who may open a page. */
type Access = {
  /** The permission the page needs. */
  perm?: Permission;
  /** Only in fleet mode; a single server sends the page to its users. */
  fleetOnly?: boolean;
  /** Panel infrastructure, closed to workspace admins. */
  panelOnly?: boolean;
};

/** A console page: where it lives, who may open it and where the navigation lists it. */
export type PageRoute = Access & {
  path: string;
  page: LazyExoticComponent<ComponentType>;
  section: Section;
  label: NavLabel;
};

/**
 * Every console page, in the navigation's order. The router, the sidebar
 * and the palette all read who may open a page from here. The server
 * serves the console for any page path, so a new page needs no server
 * change; a path missing here gets the not-found page.
 */
export const ROUTES: readonly PageRoute[] = [
  { path: '/', page: OverviewPage, section: 'overview', label: 'dashboard' },
  { path: '/users', page: UsersPage, section: 'users', label: 'allUsers' },
  { path: '/groups', page: GroupsPage, section: 'users', label: 'groups', fleetOnly: true },
  { path: '/nodes', page: NodesPage, section: 'nodes', label: 'allNodes' },
  {
    path: '/node-profiles',
    page: ProfilesPage,
    section: 'nodes',
    label: 'profiles',
    fleetOnly: true,
    panelOnly: true,
  },
  { path: '/settings', page: SettingsPage, section: 'settings', label: 'defaults' },
  {
    path: '/notifications',
    page: NotificationsPage,
    section: 'settings',
    label: 'notifications',
    perm: 'notifications:manage',
  },
  {
    path: '/sign-in',
    page: SignInSettingsPage,
    section: 'settings',
    label: 'signIn',
    perm: 'owners:manage',
    panelOnly: true,
  },
  { path: '/account', page: AccountPage, section: 'settings', label: 'account' },
  {
    path: '/admins',
    page: AdminsPage,
    section: 'organization',
    label: 'admins',
    perm: 'admins:manage',
  },
  {
    path: '/workspaces',
    page: WorkspacesPage,
    section: 'organization',
    label: 'workspaces',
    perm: 'workspaces:manage',
  },
  {
    path: '/api-tokens',
    page: TokensPage,
    section: 'organization',
    label: 'apiTokens',
    perm: 'tokens:manage',
  },
  { path: '/audit', page: AuditPage, section: 'organization', label: 'audit', perm: 'audit:read' },
  { path: '/roles', page: RolesPage, section: 'organization', label: 'roles' },
];

/** What decides which pages the signed-in admin may open. */
export type AccessFacts = {
  can: (perm: Permission) => boolean;
  workspaceAdmin: boolean;
  fleet: boolean;
};

/** The signed-in admin's access; no permission until /api/me answers. */
export function useAccess(): AccessFacts {
  const can = useCan();
  const workspaceAdmin = useMe().data?.workspace_admin ?? false;
  const fleet = useMode() === 'fleet';
  return { can, workspaceAdmin, fleet };
}

/** Whether the admin's role lets them open the page, whatever the mode. */
export function permitted(route: Access, a: AccessFacts): boolean {
  return (!route.perm || a.can(route.perm)) && !(route.panelOnly && a.workspaceAdmin);
}

/** Whether the admin may open the page now. */
export function opens(route: Access, a: AccessFacts): boolean {
  return permitted(route, a) && (!route.fleetOnly || a.fleet);
}
