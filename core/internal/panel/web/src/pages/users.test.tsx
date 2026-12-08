import { QueryClient, QueryClientProvider } from '@tanstack/preact-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact';
import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { options } from 'preact';
import { LocationProvider } from 'preact-iso';
import {
  afterAll,
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from 'vite-plus/test';

import type { Node, Overview, User } from '../api/types';
import { useUi } from '../state/ui';
import { Users } from './users';

// 6 Dec 2026, 14:02 UTC: the moment of the approved mockups.
const NOW = Date.UTC(2026, 11, 6, 14, 2) / 1000;
const MIN = 60;
const DAY = 86_400;
const GB = 1e9;
const day = (y: number, m: number, d: number) => Date.UTC(y, m - 1, d) / 1000;

function user(name: string, id8: string, fields: Partial<User>): User {
  return {
    id: `${id8}-0000-4000-8000-000000000000`,
    name,
    created_at: day(2026, 9, 1),
    used_bytes: 0,
    status: 'active',
    usage_by_node: [],
    groups: ['g-default'],
    device_limit: null,
    devices: 0,
    ...fields,
  };
}

// The ten users of docs/design/panel/index.html.
const USERS: User[] = [
  user('alice', 'fcaf6190', {
    used_bytes: 41.2 * GB,
    quota_bytes: 300 * GB,
    expires_at: day(2027, 1, 9),
    last_seen: NOW - 2 * MIN,
  }),
  user('bob-laptop', 'a39f4263', { used_bytes: 18.6 * GB, last_seen: NOW - 14 * MIN }),
  user('family-tv', '912c7221', {
    used_bytes: 97 * GB,
    quota_bytes: 100 * GB,
    expires_at: day(2026, 12, 12),
    last_seen: NOW - MIN,
    usage_by_node: [
      { node_id: 'n-ams', bytes: 61.2 * GB },
      { node_id: 'n-fra', bytes: 35.8 * GB },
    ],
  }),
  user('office-msk', '09952885', {
    used_bytes: 212 * GB,
    quota_bytes: 1000 * GB,
    expires_at: day(2027, 2, 28),
    last_seen: NOW - 3 * MIN,
  }),
  user('bridge-msk', '24666450', { used_bytes: 1120 * GB, last_seen: NOW - 5 }),
  user('guest-week', '1ace931f', {
    used_bytes: 10 * GB,
    quota_bytes: 10 * GB,
    status: 'quota_exceeded',
    expires_at: day(2026, 12, 9),
    last_seen: NOW - 3 * 3600,
  }),
  user('dmitry-phone', '6275e532', {
    used_bytes: 3.1 * GB,
    quota_bytes: 50 * GB,
    status: 'expired',
    expires_at: day(2026, 12, 5),
    last_seen: NOW - DAY,
  }),
  user('old-tablet', '681f1d26', {
    quota_bytes: 20 * GB,
    status: 'revoked',
    last_seen: day(2026, 10, 19),
  }),
  user('mira-iphone', 'c07b52de', { quota_bytes: 50 * GB, expires_at: day(2027, 3, 6) }),
  user('you', 'fa5dca3a', { used_bytes: 6.3 * GB, last_seen: NOW - 6 * MIN }),
];

const NODES: Node[] = [
  {
    id: 'n-ams',
    name: 'ams-1',
    created_at: 0,
    state: 'online',
    remote_addr: '',
    rate_bps: 0,
    used_month: 0,
    group_ids: ['g-default'],
  },
  {
    id: 'n-fra',
    name: 'fra-1',
    created_at: 0,
    state: 'online',
    remote_addr: '',
    rate_bps: 0,
    used_month: 0,
    group_ids: ['g-default'],
  },
];

function overview(rate: number): Overview {
  return {
    users_total: 10,
    users_active: 7,
    users_with_quota: 7,
    users_at_quota: 1,
    bytes_used_month: 1.5e12,
    nodes_total: 5,
    nodes_online: 3,
    rate_bps: rate,
    rate_series: [
      { t: NOW - 10, bps: 1_900_000 },
      { t: NOW, bps: rate },
    ],
  };
}

const server = setupServer();
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(NOW * 1000);
  useUi.setState({ signedIn: true, filter: '', dialog: null });
});
afterEach(() => {
  server.resetHandlers();
  cleanup();
  vi.useRealTimers();
});
afterAll(() => server.close());

function serve(users: User[], rate = 2_310_000) {
  let ov = overview(rate);
  let ovStatus = 200;
  server.use(
    http.get('/api/users', () => HttpResponse.json(users)),
    http.get('/api/nodes', () => HttpResponse.json(NODES)),
    http.get('/api/defaults', () => HttpResponse.json({ group_id: 'g-default', device_limit: 3 })),
    http.get('/api/overview', () =>
      ovStatus === 200
        ? HttpResponse.json(ov)
        : HttpResponse.json({ error: 'down' }, { status: ovStatus }),
    ),
  );
  return {
    setRate: (bps: number) => (ov = overview(bps)),
    setOverviewStatus: (status: number) => (ovStatus = status),
  };
}

function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <LocationProvider>
        <Users />
      </LocationProvider>
    </QueryClientProvider>,
  );
  return client;
}

const rows = () =>
  within(screen.getByRole('table', { name: 'Users' }))
    .getAllByRole('row')
    .slice(1);
const rowOf = (name: string) => {
  const row = rows().find((r) => within(r).queryByText(name, { selector: '.row-name' }));
  if (!row) throw new Error(`no row for ${name}`);
  return row;
};
const strip = () => within(screen.getByRole('region', { name: 'Live' }));
// Live figures: the value screen readers get (the visible digits may be mid cross-fade).
const SPOKEN = { selector: '.sr-only' };

describe('Users page', () => {
  it("counts each user's devices against their limit", async () => {
    serve([
      user('alice', 'fcaf6190', { devices: 2 }),
      user('dana', '6275e532', { devices: 3 }),
      user('bob', 'a39f4263', { devices: 4, device_limit: 5 }),
      user('carol', '912c7221', { devices: 7, device_limit: 0 }),
    ]);
    mount();
    await screen.findByText('alice');
    expect(screen.getByRole('columnheader', { name: 'Devices' })).toBeTruthy();
    const devices = (name: string) => rowOf(name).querySelector('.devices')?.textContent;
    await waitFor(() => expect(devices('alice')).toBe('2 of 3'));
    expect(devices('bob')).toBe('4 of 5');
    expect(devices('carol')).toBe('7');
    expect(rowOf('dana').querySelector('.devices.full')).toBeTruthy();
    // At the limit, the next new device is refused.
    expect(rowOf('alice').querySelector('.devices.full')).toBeNull();
    expect(rowOf('bob').querySelector('.devices.full')).toBeNull();
  });

  it("renders the mockup's ten users and the live strip", async () => {
    serve(USERS);
    mount();
    await screen.findByText('alice');
    expect(rows()).toHaveLength(10);
    expect(
      rows().map((r) => within(r).getByText(/./, { selector: '.row-name' }).textContent),
    ).toEqual(USERS.map((u) => u.name));
    expect(within(rowOf('alice')).getByText('fcaf6190')).toBeTruthy();
    expect(within(rowOf('old-tablet')).getByText('Disabled')).toBeTruthy();
    expect(within(rowOf('guest-week')).getByText('Over quota')).toBeTruthy();
    expect(within(rowOf('dmitry-phone')).getByText('yesterday')).toBeTruthy();
    expect(within(rowOf('family-tv')).getByText('in 6 days')).toBeTruthy();
    expect(within(rowOf('bob-laptop')).getByText('No limit')).toBeTruthy();
    expect(within(rowOf('alice')).getByText('2 min ago')).toBeTruthy();

    expect(await strip().findByText('2.31', SPOKEN)).toBeTruthy();
    expect(strip().getByText('Usage in December')).toBeTruthy();
    expect(strip().getByText('of 7 with a quota')).toBeTruthy();
    expect(strip().getByText('1.50', SPOKEN)).toBeTruthy();
  });

  it('narrows the rows by name or ID', async () => {
    serve(USERS);
    mount();
    await screen.findByText('alice');
    const filter = screen.getByRole('searchbox', { name: 'Filter users' });

    fireEvent.input(filter, { target: { value: 'MSK' } });
    await waitFor(() => expect(rows()).toHaveLength(2));
    expect(rowOf('office-msk')).toBeTruthy();
    expect(rowOf('bridge-msk')).toBeTruthy();

    fireEvent.input(filter, { target: { value: '912c' } });
    await waitFor(() => expect(rows()).toHaveLength(1));
    expect(rowOf('family-tv')).toBeTruthy();

    fireEvent.input(filter, { target: { value: 'nobody' } });
    expect(await screen.findByText('No users match this filter')).toBeTruthy();
  });

  it('marks a user at 97% of their quota', async () => {
    serve(USERS);
    mount();
    await screen.findByText('family-tv');
    const row = within(rowOf('family-tv'));
    expect(row.getByText('97%')).toBeTruthy();
    expect(row.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('97');
  });

  it('shows usage by node for a user', async () => {
    serve(USERS);
    mount();
    await screen.findByText('family-tv');
    const tip = within(within(rowOf('family-tv')).getByRole('tooltip'));
    await waitFor(() => expect(tip.getByText('ams-1')).toBeTruthy());
    expect(tip.getByText('61.2 GB')).toBeTruthy();
    expect(tip.getByText('fra-1')).toBeTruthy();
    expect(tip.getByText('35.8 GB')).toBeTruthy();
  });

  it('explains an empty panel', async () => {
    serve([]);
    mount();
    expect(await screen.findByRole('heading', { name: 'No users yet' })).toBeTruthy();
    expect(
      screen.getByText(
        'Add a user and the panel creates their key and a link. They open the link, or scan its QR code, in the Veil app.',
      ),
    ).toBeTruthy();
  });

  it('leaves the rows alone while only the live numbers or poll times change', async () => {
    // Observes Preact's diff hook (calls through) and counts real renders of
    // the row function; a memo bail-out does not render it.
    const diffed = vi.spyOn(options, 'diffed');
    const rowRenders = () =>
      diffed.mock.calls.filter(
        ([vnode]) => typeof vnode.type === 'function' && vnode.type.name === 'UserCard',
      ).length;
    try {
      const api = serve(USERS);
      const client = mount();
      await strip().findByText('2.31', SPOKEN);
      await screen.findByText('ams-1');
      const settled = rowRenders();

      api.setRate(2_470_000);
      await client.refetchQueries({ queryKey: ['overview'] });
      await strip().findByText('2.47', SPOKEN);
      await client.refetchQueries({ queryKey: ['users'] }); // identical list
      server.use(
        http.get('/api/nodes', () => HttpResponse.json(NODES.map((n) => ({ ...n, rate_bps: 1 })))),
      );
      await client.refetchQueries({ queryKey: ['nodes'] }); // new rates, same names
      expect(rowRenders()).toBe(settled);
    } finally {
      diffed.mockRestore();
    }
  });

  it('updates the live numbers in place', async () => {
    const api = serve(USERS);
    const client = mount();
    await strip().findByText('2.31', SPOKEN);
    const first = rows()[0];

    api.setRate(2_470_000);
    await client.refetchQueries({ queryKey: ['overview'] });
    expect(await strip().findByText('2.47', SPOKEN)).toBeTruthy();
    expect(rows()[0]).toBe(first);
  });

  it('keeps the last numbers when the panel stops answering', async () => {
    const api = serve(USERS);
    const client = mount();
    await strip().findByText('2.31', SPOKEN);

    api.setOverviewStatus(502);
    await client.refetchQueries({ queryKey: ['overview'] });
    const notice = await screen.findByRole('status');
    expect(notice.textContent).toContain(
      'The panel is not answering. These numbers are from 14:02 UTC.',
    );
    expect(strip().getByText('Throughput at 14:02 UTC')).toBeTruthy();
    expect(strip().getByText('2.31', SPOKEN)).toBeTruthy();
    expect(rows()).toHaveLength(10);

    // The panel answers again, held until the pending state has been seen.
    let answer = () => {};
    const answered = new Promise<void>((resolve) => (answer = resolve));
    server.use(
      http.get('/api/overview', async () => {
        await answered;
        return HttpResponse.json(overview(2_310_000));
      }),
    );
    fireEvent.click(within(notice).getByRole('button', { name: 'Retry' }));
    const pending = await within(notice).findByRole('button', { name: 'Retrying' });
    expect(pending).toHaveProperty('disabled', true);
    answer();
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
    expect(strip().getByText('Throughput now')).toBeTruthy();
  });

  it('says so when the panel never answered', async () => {
    serve(USERS).setOverviewStatus(502);
    mount();
    const notice = await screen.findByRole('status');
    expect(within(notice).getByText('The panel is not answering.')).toBeTruthy();
    expect(notice.textContent).not.toContain('These numbers');
    expect(strip().getByText('Throughput now')).toBeTruthy();
    expect(await screen.findByText('alice')).toBeTruthy();
  });

  it('opens the dialogs from the toolbar and the rows', async () => {
    serve(USERS);
    mount();
    await screen.findByText('alice');
    fireEvent.click(screen.getByRole('button', { name: 'Add user' }));
    expect(useUi.getState().dialog).toEqual({ kind: 'add-user' });
    const id = USERS[0]!.id;
    fireEvent.click(screen.getByRole('button', { name: 'Link for alice' }));
    expect(useUi.getState().dialog).toEqual({ kind: 'link', id });
    fireEvent.click(screen.getByRole('button', { name: 'Edit alice' }));
    expect(useUi.getState().dialog).toEqual({ kind: 'edit-user', id });
    fireEvent.click(screen.getByRole('button', { name: 'Delete alice' }));
    expect(useUi.getState().dialog).toEqual({ kind: 'delete-user', id });
  });
});
