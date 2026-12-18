import { useNavigate } from 'react-router';

import { useLogout } from '@/domains/auth/api';
import { isFullNode, isJoined, useNodes } from '@/domains/nodes/api';
import { useMode } from '@/domains/nodes/mode';
import { useUsers } from '@/domains/users/api';
import { useSwitchWorkspace, useWorkspaceChrome } from '@/domains/workspaces/api';
import { useCan } from '@/shared/api/me';
import type { JoinedNode, User } from '@/shared/api/types';
import { i18n } from '@/shared/i18n';
import { formatBytes, formatDate, formatRate } from '@/shared/lib/format';
import { useUi } from '@/shared/state/ui';

import { useNav } from '../nav';
import type { Scope } from './fuzzy';

export type Tone = 'ok' | 'warn' | 'bad' | 'muted';

export type Preview = {
  kind: string;
  sub: string;
  subTone: Tone;
  bar?: { label: string; value: string; pct: number; tone: Tone };
  facts: [string, string][];
  note?: string;
};

/** The result groups in the order they show; each is also its heading's key. */
export const GROUPS = ['nodes', 'users', 'commands', 'goTo'] as const satisfies readonly (
  | Scope
  | 'goTo'
)[];

export type PaletteItem = {
  id: string;
  group: (typeof GROUPS)[number];
  title: string;
  mono?: boolean;
  meta?: string;
  tone?: Tone;
  shortcut?: string;
  preview: Preview;
  run: () => void;
};

const STATUS_TONE: Record<User['status'], Tone> = {
  active: 'ok',
  revoked: 'muted',
  expired: 'bad',
  quota_exceeded: 'warn',
  on_hold: 'muted',
};

const t = i18n.getFixedT(null, 'nav', 'palette');

function userItem(u: User, open: (id: string) => void): PaletteItem {
  const pct = u.quota_bytes ? Math.min(100, Math.round((u.used_bytes / u.quota_bytes) * 100)) : 0;
  const tone = STATUS_TONE[u.status];
  const usage = u.quota_bytes
    ? t('usage', { used: formatBytes(u.used_bytes), limit: formatBytes(u.quota_bytes) })
    : formatBytes(u.used_bytes);
  return {
    id: `user:${u.id}`,
    group: 'users',
    title: u.name,
    mono: true,
    meta: usage,
    tone: tone === 'ok' ? undefined : tone,
    preview: {
      kind: t('kind.user'),
      sub: i18n.t(`common:status.${u.status}`),
      subTone: tone,
      bar: u.quota_bytes
        ? { label: t('fact.traffic'), value: `${pct}%`, pct, tone: pct >= 90 ? 'warn' : 'muted' }
        : undefined,
      facts: [
        [t('fact.expires'), u.expires_at ? formatDate(u.expires_at) : t('never')],
        [t('fact.devices'), String(u.devices)],
        [t('fact.id'), u.id.slice(0, 8)],
      ],
    },
    run: () => open(u.id),
  };
}

function nodeItem(n: JoinedNode, open: (id: string) => void): PaletteItem {
  const online = n.state === 'online';
  // A workspace admin sees neither a node's load nor its setup.
  const full = isFullNode(n) ? n : undefined;
  return {
    id: `node:${n.id}`,
    group: 'nodes',
    title: n.name,
    mono: true,
    meta: online ? full && formatRate(full.rate_bps) : t('offlineMeta'),
    tone: online ? undefined : 'bad',
    preview: {
      kind: t('kind.node'),
      sub: online ? t('online') : t('offline'),
      subTone: online ? 'ok' : 'bad',
      facts: full
        ? [
            [t('fact.sessions'), String(full.info?.sessions ?? 0)],
            [t('fact.trafficMonth'), formatBytes(full.used_month)],
            [t('fact.version'), full.info?.version ?? t('unknown')],
            [t('fact.address'), full.info?.public_host ?? full.remote_addr],
          ]
        : [],
    },
    run: () => open(n.id),
  };
}

function command(
  id: string,
  title: string,
  note: string,
  run: () => void,
  shortcut?: string,
): PaletteItem {
  return {
    id: `cmd:${id}`,
    group: 'commands',
    title,
    shortcut,
    preview: { kind: t('kind.command'), sub: note, subTone: 'muted', facts: [] },
    run,
  };
}

/** Everything the palette can find or run: users, nodes, commands and pages. */
export function usePaletteItems(): PaletteItem[] {
  const navigate = useNavigate();
  const mode = useMode();
  const nav = useNav();
  const open = useUi((s) => s.open);
  const logout = useLogout();
  const can = useCan();
  const users = useUsers().data ?? [];
  const nodes = (useNodes().data ?? []).filter(isJoined);
  const chrome = useWorkspaceChrome();
  const switchTo = useSwitchWorkspace();

  const openUser = (id: string) => navigate(`/users?user=${encodeURIComponent(id)}`);
  const openNode = (id: string) => navigate(`/nodes?node=${encodeURIComponent(id)}`);

  const commands = [
    ...(can('users:write')
      ? [command('add-user', t('cmd.addUser'), t('cmd.addUserNote'), () => open('add-user'), 'U')]
      : []),
    ...(!can('nodes:write')
      ? []
      : [
          mode === 'fleet'
            ? command(
                'add-node',
                t('cmd.addNode'),
                t('cmd.addNodeNote'),
                () => open('add-node'),
                'N',
              )
            : command('add-server', t('cmd.addServer'), t('cmd.addServerNote'), () =>
                open('add-node'),
              ),
        ]),
    ...(chrome.shown
      ? [{ id: '', name: t('allWorkspaces') }, ...chrome.workspaces]
          .filter((w) => w.id !== chrome.current)
          .map((w) =>
            command(`workspace:${w.id}`, t('cmd.show', { name: w.name }), t('cmd.showNote'), () =>
              switchTo(w.id),
            ),
          )
      : []),
    command('sign-out', t('cmd.signOut'), t('cmd.signOutNote'), () => logout.mutate()),
  ];
  const pages: PaletteItem[] = nav.flatMap((c) =>
    c.links.map((l) => ({
      id: `page:${l.to}`,
      group: 'goTo' as const,
      title: `${c.label} · ${l.label}`,
      preview: { kind: t('kind.page'), sub: t('opensHere'), subTone: 'muted' as const, facts: [] },
      run: () => navigate(l.to),
    })),
  );

  return [
    ...(mode === 'fleet' ? nodes.map((n) => nodeItem(n, openNode)) : []),
    ...users.map((u) => userItem(u, openUser)),
    ...commands,
    ...pages,
  ];
}
