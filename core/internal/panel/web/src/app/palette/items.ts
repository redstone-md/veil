import { useNavigate } from 'react-router';

import { useCan } from '@/domains/access/api';
import { useLogout } from '@/domains/auth/api';
import { isJoined, useNodes } from '@/domains/nodes/api';
import { useUsers } from '@/domains/users/api';
import { useSwitchWorkspace, useWorkspaceChrome } from '@/domains/workspaces/api';
import type { JoinedNode, User } from '@/shared/api/types';
import { formatBytes, formatDate, formatRate } from '@/shared/lib/format';
import { useUi } from '@/shared/state/ui';

import { useMode } from '../mode';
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

export type PaletteItem = {
  id: string;
  group: Scope | 'Go to';
  title: string;
  mono?: boolean;
  meta?: string;
  tone?: Tone;
  shortcut?: string;
  preview: Preview;
  run: () => void;
};

const STATUS: Record<User['status'], [string, Tone]> = {
  active: ['Active', 'ok'],
  revoked: ['Disabled', 'muted'],
  expired: ['Expired', 'bad'],
  quota_exceeded: ['Limited', 'warn'],
  on_hold: ['On hold', 'muted'],
};

function userItem(u: User, open: (id: string) => void): PaletteItem {
  const pct = u.quota_bytes ? Math.min(100, Math.round((u.used_bytes / u.quota_bytes) * 100)) : 0;
  const [status, tone] = STATUS[u.status];
  const usage = u.quota_bytes
    ? `${formatBytes(u.used_bytes)} of ${formatBytes(u.quota_bytes)}`
    : formatBytes(u.used_bytes);
  return {
    id: `user:${u.id}`,
    group: 'Users',
    title: u.name,
    mono: true,
    meta: usage,
    tone: tone === 'ok' ? undefined : tone,
    preview: {
      kind: 'User',
      sub: status,
      subTone: tone,
      bar: u.quota_bytes
        ? { label: 'Traffic', value: `${pct}%`, pct, tone: pct >= 90 ? 'warn' : 'muted' }
        : undefined,
      facts: [
        ['Expires', u.expires_at ? formatDate(u.expires_at) : 'Never'],
        ['Devices', String(u.devices)],
        ['ID', u.id.slice(0, 8)],
      ],
    },
    run: () => open(u.id),
  };
}

function nodeItem(n: JoinedNode, open: (id: string) => void): PaletteItem {
  const online = n.state === 'online';
  return {
    id: `node:${n.id}`,
    group: 'Nodes',
    title: n.name,
    mono: true,
    meta: online ? formatRate(n.rate_bps) : 'offline',
    tone: online ? undefined : 'bad',
    preview: {
      kind: 'Node',
      sub: online ? 'Online' : 'Offline',
      subTone: online ? 'ok' : 'bad',
      facts: [
        ['Sessions', String(n.info?.sessions ?? 0)],
        ['Traffic this month', formatBytes(n.used_month)],
        ['Version', n.info?.version ?? 'unknown'],
        ['Address', n.info?.public_host ?? n.remote_addr],
      ],
    },
    run: () => open(n.id),
  };
}

function command(title: string, note: string, run: () => void, shortcut?: string): PaletteItem {
  return {
    id: `cmd:${title}`,
    group: 'Commands',
    title,
    shortcut,
    preview: { kind: 'Command', sub: note, subTone: 'muted', facts: [] },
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
      ? [
          command(
            'Add user',
            'Name, traffic limit, expiry and groups.',
            () => open('add-user'),
            'U',
          ),
        ]
      : []),
    ...(!can('nodes:write')
      ? []
      : [
          mode === 'fleet'
            ? command(
                'Add node',
                'A join command to run on the new server.',
                () => open('add-node'),
                'N',
              )
            : command(
                'Add a second server',
                'Turns on the fleet view: node list, groups, per-node figures.',
                () => open('add-node'),
              ),
        ]),
    ...(chrome.shown
      ? [{ id: '', name: 'All workspaces' }, ...chrome.workspaces]
          .filter((w) => w.id !== chrome.current)
          .map((w) =>
            command(`Show ${w.name}`, 'Narrows the lists to this workspace.', () => switchTo(w.id)),
          )
      : []),
    command('Sign out', 'Ends this browser session.', () => logout.mutate()),
  ];
  const pages: PaletteItem[] = nav.flatMap((c) =>
    c.links.map((l) => ({
      id: `page:${l.to}`,
      group: 'Go to' as const,
      title: `${c.label} · ${l.label}`,
      preview: { kind: 'Page', sub: 'Opens in this tab', subTone: 'muted' as const, facts: [] },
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
