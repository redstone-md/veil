import { isFullNode } from '@/domains/nodes/api';
import type { JoinedNode, User } from '@/shared/api/types';
import { i18n } from '@/shared/i18n';
import { isOlder } from '@/shared/lib/version';

const DAY = 86_400;
const SOON = 7 * DAY;

export type Attention = {
  id: string;
  tone: 'bad' | 'warn';
  title: string;
  detail: string;
  to: string;
  action: string;
};

/** What an operator should look at now, worst first: nodes down, users cut off, then what is coming up. */
export function attentionItems(
  nodes: JoinedNode[],
  users: User[],
  panelVersion: string | undefined,
  now: number,
): Attention[] {
  const t = i18n.getFixedT(null, 'overview', 'attention');
  const down = nodes
    .filter((n) => n.state === 'offline')
    .map<Attention>((n) => ({
      id: `down:${n.id}`,
      tone: 'bad',
      title: t('offline', { name: n.name }),
      detail: t('offlineDetail'),
      to: `/nodes?node=${encodeURIComponent(n.id)}`,
      action: t('open'),
    }));
  const limited = users.filter((u) => u.status === 'quota_exceeded');
  const expiring = users.filter(
    (u) => u.status === 'active' && u.expires_at !== undefined && u.expires_at - now < SOON,
  );
  // A workspace admin's nodes carry neither their version nor their cap.
  const full = nodes.filter(isFullNode);
  const outdated = panelVersion
    ? full.filter((n) => n.info && isOlder(n.info.version, panelVersion))
    : [];
  const capped = full
    .filter((n) => n.traffic.cap_reached)
    .map<Attention>((n) => ({
      id: `capped:${n.id}`,
      tone: 'bad',
      title: t('capped', { name: n.name }),
      detail: t('cappedDetail'),
      to: `/nodes?node=${encodeURIComponent(n.id)}`,
      action: t('open'),
    }));
  const out: Attention[] = [...down, ...capped];
  if (limited.length > 0) {
    out.push({
      id: 'limited',
      tone: 'warn',
      title: t('limited', { count: limited.length }),
      detail: t('limitedDetail'),
      to: '/users?status=quota_exceeded',
      action: t('review'),
    });
  }
  if (expiring.length > 0) {
    out.push({
      id: 'expiring',
      tone: 'warn',
      title: t('expiring', { count: expiring.length }),
      detail: t('expiringDetail'),
      to: '/users?status=expiring',
      action: t('review'),
    });
  }
  if (outdated.length > 0) {
    out.push({
      id: 'outdated',
      tone: 'warn',
      title: t('outdated', { count: outdated.length }),
      detail: t('outdatedDetail', { version: panelVersion }),
      to: '/nodes',
      action: t('nodes'),
    });
  }
  return out;
}
