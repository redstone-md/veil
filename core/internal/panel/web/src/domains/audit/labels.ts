import type { AuditEntry } from '@/shared/api/types';

/** Action codes by family, in the order the filter lists them, with the panel's words for each. */
export const ACTION_FAMILIES: { family: string; label: string; actions: Record<string, string> }[] =
  [
    {
      family: 'auth',
      label: 'Sign-in',
      actions: {
        'auth.login': 'Signed in',
        'auth.login_failed': 'Failed sign-in',
        'auth.logout': 'Signed out',
        'auth.2fa_failed': 'Wrong two-step code',
        'auth.oidc_login': 'Signed in with SSO',
        'auth.oidc_failed': 'Failed SSO sign-in',
        'auth.2fa_started': 'Started authenticator setup',
        'auth.2fa_enabled': 'Turned on authenticator app',
        'auth.2fa_disabled': 'Turned off authenticator app',
        'auth.recovery_codes_renewed': 'Made new recovery codes',
        'auth.passkey_added': 'Added passkey',
        'auth.passkey_removed': 'Removed passkey',
        'auth.oidc_linked': 'Linked SSO account',
        'auth.oidc_unlinked': 'Unlinked SSO account',
        'auth.settings_update': 'Changed sign-in settings',
      },
    },
    {
      family: 'access',
      label: 'Access',
      actions: { 'access.denied': 'Refused by role' },
    },
    {
      family: 'user',
      label: 'Users',
      actions: {
        'user.create': 'Added user',
        'user.update': 'Edited user',
        'user.delete': 'Deleted user',
        'user.reset_key': 'Reset key',
        'user.reset_usage': 'Reset traffic',
        'user.remove_device': 'Removed device',
        'user.period_reset': 'Traffic period ended',
        'user.hold_ended': 'First connection, expiry started',
        'user.status_change': 'Status changed',
      },
    },
    {
      family: 'users',
      label: 'All users',
      actions: { 'users.import': 'Imported users', 'users.month_reset': 'Monthly traffic reset' },
    },
    {
      family: 'group',
      label: 'Groups',
      actions: {
        'group.create': 'Added group',
        'group.update': 'Renamed group',
        'group.delete': 'Deleted group',
      },
    },
    {
      family: 'node',
      label: 'Nodes',
      actions: {
        'node.create': 'Made join command',
        'node.join_command': 'Re-issued join command',
        'node.joined': 'Node joined',
        'node.update': 'Changed node groups',
        'node.delete': 'Removed node',
        'node.set_profile': 'Assigned profile',
        'node.command': 'Sent command',
        'node.command_failed': 'Command failed on node',
      },
    },
    {
      family: 'nodes',
      label: 'Several nodes',
      actions: { 'nodes.command': 'Sent command to nodes' },
    },
    {
      family: 'profile',
      label: 'Node profiles',
      actions: {
        'profile.create': 'Added profile',
        'profile.update': 'Edited profile',
        'profile.delete': 'Deleted profile',
      },
    },
    {
      family: 'defaults',
      label: 'Settings',
      actions: { 'defaults.update': 'Changed defaults' },
    },
    {
      family: 'admin',
      label: 'Admins',
      actions: {
        'admin.create': 'Added admin',
        'admin.update': 'Changed admin',
        'admin.delete': 'Removed admin',
        'admin.reset_password': 'Reset admin password',
        'admin.2fa_reset': 'Reset admin two-step verification',
        'admin.password_change': 'Changed own password',
        'admin.password_change_failed': 'Wrong current password',
      },
    },
    {
      family: 'token',
      label: 'API tokens',
      actions: { 'token.create': 'Created token', 'token.delete': 'Revoked token' },
    },
    {
      family: 'channel',
      label: 'Notifications',
      actions: {
        'channel.create': 'Added notification channel',
        'channel.update': 'Changed notification channel',
        'channel.delete': 'Removed notification channel',
        'channel.rotate_secret': 'Rotated webhook secret',
        'channel.test': 'Sent test notification',
      },
    },
    {
      family: 'notifications',
      label: 'Notification settings',
      actions: { 'notifications.settings_update': 'Changed notification thresholds' },
    },
    {
      family: 'backup',
      label: 'Backups',
      actions: {
        'backup.create': 'Took a snapshot',
        'backup.download': 'Downloaded a snapshot',
        'backup.delete': 'Deleted a snapshot',
        'backup.settings_update': 'Changed the backup schedule',
      },
    },
  ];

const ACTION_LABEL = new Map(ACTION_FAMILIES.flatMap((f) => Object.entries(f.actions)));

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
  return ACTION_LABEL.get(action) ?? action;
}

/** Who acted, in words: the admin, through which token, or the panel itself. */
export function actorLabel(e: AuditEntry): string {
  if (e.actor === 'system') return 'Panel';
  if (e.actor === '') return 'Unknown';
  return e.token ? `${e.actor} via ${e.token.name}` : e.actor;
}

/** The target as one line: its label, else its ID. */
export function targetLabel(e: AuditEntry): string {
  if (!e.target) return '';
  return e.target.label || e.target.id;
}
