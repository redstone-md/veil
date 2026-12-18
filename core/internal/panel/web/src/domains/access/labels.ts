import type { Permission, Role, WorkspaceGrant } from '@/shared/api/types';
import { i18n } from '@/shared/i18n';

/** A role's name. */
export function roleName(role: Role): string {
  return i18n.t(`access:role.${role}`);
}

/** One line on what a role is for. */
export function roleSummary(role: Role): string {
  return i18n.t(`access:roleSummary.${role}`);
}

/** What a permission lets an admin do. Resource keys spell "area:verb" as "area_verb". */
export function permissionName(perm: Permission): string {
  const [area = '', verb = ''] = perm.split(':');
  return i18n.t(`access:permission.${area}_${verb}` as 'access:permission.users_read');
}

/**
 * An admin's access in words: their panel-wide role, or their role in each
 * workspace ("Operator in Acme"). names maps workspace IDs to names.
 */
export function accessLabel(
  role: Role | '',
  grants: WorkspaceGrant[],
  names: (id: string) => string,
): string {
  if (role) return roleName(role);
  return grants
    .map((g) => i18n.t('access:roleIn', { role: roleName(g.role), workspace: names(g.workspace) }))
    .join(', ');
}
