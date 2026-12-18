import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MotionConfig } from 'motion/react';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import type { MeWorkspace, Node, User } from '@/shared/api/types';
import { useUi } from '@/shared/state/ui';
import { SidebarProvider } from '@/shared/ui/sidebar';
import { meHandler, mockApi, renderApp } from '@/test/render';

import { useNav } from '../nav';
import { AppSidebar } from '../shell/app-sidebar';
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
  effective_device_limit: 0,
  devices: 0,
  note: '',
  tags: [],
  reset_strategy: 'month',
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
    http.get('/api/users/count', () => HttpResponse.json({ total: 1234 })),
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

  it('counts users for an admin who may read users but not the overview', async () => {
    server.use(meHandler('viewer', ['users:read']));
    renderApp(<UsersBadge />);
    expect(await screen.findByText('badge: 1,234')).toBeTruthy();
  });
});

describe('the palette', () => {
  it('moves through the results with the arrow keys from anywhere in it', async () => {
    const bob: User = { ...alice, id: 'u2', name: 'bob' };
    server.use(http.get('/api/users', () => HttpResponse.json([alice, bob])));
    renderApp(
      <MotionConfig skipAnimations>
        <CommandPalette />
      </MotionConfig>,
    );
    act(() => useUi.getState().open('palette'));
    fireEvent.change(await screen.findByRole('combobox', { name: 'Search or run a command' }), {
      target: { value: '@' },
    });
    const option = (name: RegExp) => screen.getByRole('option', { name });
    await waitFor(() => expect(option(/alice/).getAttribute('aria-selected')).toBe('true'));

    fireEvent.keyDown(screen.getByRole('listbox', { name: 'Results' }), { key: 'ArrowDown' });
    expect(option(/bob/).getAttribute('aria-selected')).toBe('true');
    expect(option(/alice/).getAttribute('aria-selected')).toBe('false');
  });
});

const soleNode: Node = {
  id: 'n1',
  name: 'n1',
  state: 'online',
  created_at: 0,
  remote_addr: '203.0.113.1',
  rate_bps: 0,
  used_month: 0,
  group_ids: ['g1'],
  profile_id: '',
  profile: { state: 'none' },
  country: '',
  region: '',
  traffic: {
    cap_bytes: null,
    alert_pct: null,
    reset_day: 1,
    multiplier: 1,
    used: 0,
    period_start: 0,
    cap_reached: false,
  },
};

/** The sidebar and palette of one server, on the Roles page so the Organization pages show. */
function renderShell() {
  server.use(
    http.get('/api/nodes', () => HttpResponse.json([soleNode])),
    http.get('/api/version', () => HttpResponse.json({ version: 'v1', commit: '', date: '' })),
  );
  renderApp(
    <MotionConfig skipAnimations>
      <SidebarProvider>
        <AppSidebar />
      </SidebarProvider>
      <CommandPalette />
    </MotionConfig>,
    '/roles',
  );
}

describe('the Workspaces page', () => {
  it('stays out of a single server’s sidebar but the palette still finds it', async () => {
    renderShell();
    expect(await screen.findByText('Single server')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Roles' })).toBeTruthy();
    expect(screen.queryByRole('link', { name: 'Workspaces' })).toBeNull();

    act(() => useUi.getState().open('palette'));
    fireEvent.change(await screen.findByRole('combobox'), { target: { value: 'workspaces' } });
    // The title is highlighted letter by letter, so the options are read as text.
    const options = screen.getAllByRole('option').map((o) => o.textContent);
    expect(options).toContain('Organization · Workspaces');
  });

  it('shows in the sidebar once there is more than one workspace', async () => {
    const two: MeWorkspace[] = [
      { id: 'default', name: 'Default' },
      { id: 'ws-acme', name: 'Acme' },
    ];
    server.use(meHandler(undefined, undefined, two));
    renderShell();
    expect(await screen.findByRole('link', { name: 'Workspaces' })).toBeTruthy();
  });
});
