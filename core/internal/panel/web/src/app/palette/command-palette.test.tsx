import { act, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MotionConfig } from 'motion/react';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import type { Overview, User } from '@/shared/api/types';
import { useUi } from '@/shared/state/ui';
import { mockApi, renderApp } from '@/test/render';

import { useNav } from '../nav';
import { CommandPalette } from './command-palette';

const server = mockApi();

const alice: User = {
  id: 'u1',
  name: 'alice',
  workspace: 'default',
  created_at: 0,
  used_bytes: 0,
  status: 'active',
  usage_by_node: [],
  groups: ['g1'],
  device_limit: null,
  devices: 0,
  note: '',
  tags: [],
  reset_strategy: 'month',
};

const overview: Overview = {
  users_total: 1234,
  users_active: 1234,
  users_on_hold: 0,
  users_with_quota: 0,
  users_at_quota: 0,
  bytes_used_month: 0,
  nodes_total: 1,
  nodes_online: 1,
  rate_bps: 0,
  rate_series: [],
};

let userLists: number;

beforeEach(() => {
  userLists = 0;
  useUi.setState({ signedIn: true, overlay: null });
  server.use(
    http.get('/api/users', () => {
      userLists++;
      return HttpResponse.json([alice]);
    }),
    http.get('/api/nodes', () => HttpResponse.json([])),
    http.get('/api/overview', () => HttpResponse.json(overview)),
  );
});

/** The users badge the navigation shows. */
function UsersBadge() {
  const badge = useNav()
    .flatMap((c) => c.links)
    .find((l) => l.to === '/users')?.badge;
  return <p>badge: {badge ?? 'none'}</p>;
}

describe('the shell', () => {
  it('counts users without listing them, and lists them only for the open palette', async () => {
    // Without motion: the highlight's spring would outlive the test in happy-dom.
    renderApp(
      <MotionConfig skipAnimations>
        <UsersBadge />
        <CommandPalette />
      </MotionConfig>,
    );
    expect(await screen.findByText('badge: 1,234')).toBeTruthy();
    expect(userLists).toBe(0);

    act(() => useUi.getState().open('palette'));
    expect(await screen.findByRole('option', { name: /alice/ })).toBeTruthy();
    await waitFor(() => expect(userLists).toBe(1));
  });
});
