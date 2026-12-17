import type { JoinedNode, User } from '@/shared/api/types';
import { plural } from '@/shared/lib/format';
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
  const down = nodes
    .filter((n) => n.state === 'offline')
    .map<Attention>((n) => ({
      id: `down:${n.id}`,
      tone: 'bad',
      title: `${n.name} is offline`,
      detail: 'Its users connect through the other nodes of their groups.',
      to: `/nodes?node=${encodeURIComponent(n.id)}`,
      action: 'Open',
    }));
  const limited = users.filter((u) => u.status === 'quota_exceeded');
  const expiring = users.filter(
    (u) => u.status === 'active' && u.expires_at !== undefined && u.expires_at - now < SOON,
  );
  const outdated = panelVersion
    ? nodes.filter((n) => n.info && isOlder(n.info.version, panelVersion))
    : [];
  const capped = nodes
    .filter((n) => n.traffic.cap_reached)
    .map<Attention>((n) => ({
      id: `capped:${n.id}`,
      tone: 'bad',
      title: `${n.name} reached its traffic cap`,
      detail: 'Clients are not offered it until its period resets or the cap is raised.',
      to: `/nodes?node=${encodeURIComponent(n.id)}`,
      action: 'Open',
    }));
  const out: Attention[] = [...down, ...capped];
  if (limited.length > 0) {
    out.push({
      id: 'limited',
      tone: 'warn',
      title: `${plural(limited.length, 'user')} reached their traffic limit`,
      detail: 'They are cut off until the limit is raised or reset.',
      to: '/users?status=quota_exceeded',
      action: 'Review',
    });
  }
  if (expiring.length > 0) {
    out.push({
      id: 'expiring',
      tone: 'warn',
      title: `${plural(expiring.length, 'user')} ${expiring.length === 1 ? 'expires' : 'expire'} within a week`,
      detail: 'Extend them before their apps stop connecting.',
      to: '/users?status=expiring',
      action: 'Review',
    });
  }
  if (outdated.length > 0) {
    out.push({
      id: 'outdated',
      tone: 'warn',
      title: `${plural(outdated.length, 'node')} ${outdated.length === 1 ? 'runs' : 'run'} an older release`,
      detail: `The panel is ${panelVersion}.`,
      to: '/nodes',
      action: 'Nodes',
    });
  }
  return out;
}
