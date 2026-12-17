import { i18n, tKey } from '@/shared/i18n';

import type { EventDomain } from './types';

/** The event types the console has words for. */
const KNOWN = new Set([
  'user.created',
  'user.deleted',
  'user.expiring',
  'user.expired',
  'user.quota_warning',
  'user.quota_reached',
  'user.hold_ended',
  'node.joined',
  'node.offline',
  'node.online',
  'node.outdated',
  'node.action_failed',
  'node.traffic_alert',
  'node.traffic_cap_reached',
  'node.renewal_due',
  'admin.login_failed',
  'backup.failed',
  'test',
]);

/** The panel's words for an event type; an unknown type shows as it is. */
export function eventLabel(type: string): string {
  return KNOWN.has(type) ? tKey(`notifications:event.${type}`) : type;
}

/** What a group of events is about. */
export function domainLabel(domain: EventDomain): string {
  return i18n.t(`notifications:domain.${domain}`);
}
