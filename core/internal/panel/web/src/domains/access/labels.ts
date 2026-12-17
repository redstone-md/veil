import type { Permission, Role } from '@/shared/api/types';

import type { WorkspaceGrant } from '@/shared/api/types';

export const ROLE_LABEL: Record<Role, string> = {
  owner: 'Owner',
  admin: 'Admin',
  operator: 'Operator',
  viewer: 'Viewer',
  billing: 'Billing',
};

/** One line on what a role is for. */
export const ROLE_SUMMARY: Record<Role, string> = {
  owner: 'Everything, including other owners.',
  admin: 'Everything except owners.',
  operator: 'Users, nodes and groups. No admins, tokens, settings or audit log.',
  viewer: 'Sees everything except user links. Changes nothing.',
  billing: 'Sees everything except user links. Changes traffic limits and expiry.',
};

export const PERMISSION_LABEL: Record<Permission, string> = {
  'overview:read': 'Overview',
  'users:read': 'Users: view, export',
  'users:links': 'Users: connection links',
  'users:billing': 'Users: traffic limit, expiry, traffic reset',
  'users:write': 'Users: create, edit, import, reset key',
  'users:delete': 'Users: delete',
  'groups:read': 'Groups: view',
  'groups:write': 'Groups: create, rename, delete',
  'nodes:read': 'Nodes: view',
  'nodes:write': 'Nodes: add, edit, remove',
  'nodes:manage': 'Nodes: profiles, restart, update, drain, logs',
  'settings:read': 'Settings: view',
  'settings:write': 'Settings: change',
  'admins:manage': 'Admins: add, change, remove',
  'owners:manage': 'Owners: grant, change, remove',
  'tokens:manage': 'API tokens',
  'audit:read': 'Audit log: view, export',
  'metrics:read': 'Prometheus metrics',
  'notifications:manage': 'Notifications: webhooks, Telegram',
  'workspaces:manage': 'Workspaces: create, set limits, delete',
  'backups:manage': 'Backups: schedule, download, delete',
};

/**
 * An admin's access in words: their panel-wide role, or their role in each
 * workspace ("Operator in Acme"). names maps workspace IDs to names.
 */
export function accessLabel(
  role: Role | '',
  grants: WorkspaceGrant[],
  names: (id: string) => string,
): string {
  if (role) return ROLE_LABEL[role];
  return grants.map((g) => `${ROLE_LABEL[g.role]} in ${names(g.workspace)}`).join(', ');
}
