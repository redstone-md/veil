import type { EventDomain } from './types';

/** The panel's words for each event type; an unknown type shows as it is. */
export const EVENT_LABEL: Record<string, string> = {
  'user.created': 'User created',
  'user.deleted': 'User deleted',
  'user.expiring': 'Expiry approaching',
  'user.expired': 'User expired',
  'user.quota_warning': 'Traffic limit approaching',
  'user.quota_reached': 'Traffic limit reached',
  'user.hold_ended': 'First connection after hold',
  'node.joined': 'Node joined',
  'node.offline': 'Node offline',
  'node.online': 'Node back online',
  'node.outdated': 'Node on an older release',
  'node.action_failed': 'Node command failed',
  'node.traffic_alert': 'Node near its traffic cap',
  'node.traffic_cap_reached': 'Node reached its traffic cap',
  'node.renewal_due': 'Node renews soon',
  'admin.login_failed': 'Repeated failed sign-ins',
  'backup.failed': 'Backup failed',
  test: 'Test',
};

export const DOMAIN_LABEL: Record<EventDomain, string> = {
  user: 'Users',
  node: 'Nodes',
  admin: 'Security',
  panel: 'Panel',
};

export function eventLabel(type: string): string {
  return EVENT_LABEL[type] ?? type;
}
