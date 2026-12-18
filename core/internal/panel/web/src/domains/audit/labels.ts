import type { AuditEntry } from '@/shared/api/types';
import { i18n, tKey } from '@/shared/i18n';

/** Action codes by family, in the order the filter lists them; their words are in the audit resources. */
export const ACTION_FAMILIES: { family: string; actions: string[] }[] = [
  {
    family: 'auth',
    actions: [
      'auth.login',
      'auth.login_failed',
      'auth.logout',
      'auth.2fa_failed',
      'auth.oidc_login',
      'auth.oidc_failed',
      'auth.2fa_started',
      'auth.2fa_enabled',
      'auth.2fa_disabled',
      'auth.recovery_codes_renewed',
      'auth.passkey_added',
      'auth.passkey_removed',
      'auth.oidc_linked',
      'auth.oidc_unlinked',
      'auth.settings_update',
    ],
  },
  { family: 'access', actions: ['access.denied'] },
  {
    family: 'user',
    actions: [
      'user.create',
      'user.update',
      'user.delete',
      'user.reset_key',
      'user.reset_usage',
      'user.remove_device',
      'user.period_reset',
      'user.hold_ended',
      'user.status_change',
    ],
  },
  { family: 'users', actions: ['users.import', 'users.month_reset'] },
  { family: 'group', actions: ['group.create', 'group.update', 'group.delete'] },
  {
    family: 'node',
    actions: [
      'node.create',
      'node.join_command',
      'node.joined',
      'node.update',
      'node.delete',
      'node.set_profile',
      'node.command',
      'node.command_failed',
    ],
  },
  { family: 'nodes', actions: ['nodes.command'] },
  { family: 'profile', actions: ['profile.create', 'profile.update', 'profile.delete'] },
  { family: 'defaults', actions: ['defaults.update'] },
  {
    family: 'admin',
    actions: [
      'admin.create',
      'admin.update',
      'admin.delete',
      'admin.reset_password',
      'admin.2fa_reset',
      'admin.password_change',
      'admin.password_change_failed',
    ],
  },
  { family: 'token', actions: ['token.create', 'token.delete'] },
  {
    family: 'channel',
    actions: [
      'channel.create',
      'channel.update',
      'channel.delete',
      'channel.rotate_secret',
      'channel.test',
    ],
  },
  { family: 'notifications', actions: ['notifications.settings_update'] },
  {
    family: 'backup',
    actions: ['backup.create', 'backup.download', 'backup.delete', 'backup.settings_update'],
  },
];

const KNOWN = new Set(ACTION_FAMILIES.flatMap((f) => f.actions));

/** A family's name, for the filter. */
export function familyLabel(family: string): string {
  return tKey(`audit:family.${family}`);
}

/** Security events: worth a second look when scanning the log. */
export const ALERT_ACTIONS = new Set([
  'auth.login_failed',
  'auth.2fa_failed',
  'auth.oidc_failed',
  'admin.2fa_reset',
  'access.denied',
  'admin.password_change_failed',
]);

/** The panel's words for an action; an unknown code shows as it is. */
export function actionLabel(action: string): string {
  return KNOWN.has(action) ? tKey(`audit:action.${action}`) : action;
}

/** Who acted, in words: the admin, through which token, or the panel itself. */
export function actorLabel(e: AuditEntry): string {
  if (e.actor === 'system') return i18n.t('audit:actor.system');
  if (e.actor === '') return i18n.t('audit:actor.unknown');
  return e.token
    ? i18n.t('audit:actor.viaToken', { actor: e.actor, token: e.token.name })
    : e.actor;
}

/** A target's kind in words ("user", "node"); an unknown kind shows as it is. */
export function targetType(type: string): string {
  return /^[a-z_]+$/.test(type) ? tKey(`audit:targetType.${type}`, { defaultValue: type }) : type;
}

/** The target as one line: its label, else its ID. */
export function targetLabel(e: AuditEntry): string {
  if (!e.target) return '';
  return e.target.label || e.target.id;
}
