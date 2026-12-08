import { QueryClient, QueryClientProvider } from '@tanstack/preact-query';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact';
import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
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

import type { Defaults, Device, Group, Node, NodeInfo, Overview, User } from '../api/types';
import { Users } from '../pages/users';
import { useUi } from '../state/ui';
import { Dialogs } from './dialogs';

// 6 Dec 2026, 14:02 UTC: the moment of the approved mockups.
const NOW = Date.UTC(2026, 11, 6, 14, 2) / 1000;
const GB = 1e9;
const ALICE: User = {
  id: 'fcaf6190-0000-4000-8000-000000000000',
  name: 'alice',
  created_at: 0,
  used_bytes: 97 * GB,
  quota_bytes: 100 * GB,
  expires_at: Date.UTC(2026, 11, 12, 23, 59, 59) / 1000,
  status: 'active',
  usage_by_node: [],
  groups: ['g-default'],
  device_limit: 3,
  devices: 2,
};
const NEW_USER: User = {
  ...ALICE,
  id: 'c07b52de-0000-4000-8000-000000000000',
  name: 'sasha-pixel',
};

const INFO: NodeInfo = {
  version: '1',
  uptime_s: 1,
  sessions: 0,
  static_pubkey_b64: 'k',
  transports: [],
};
const node = (id: string, name: string, online: boolean, info?: NodeInfo): Node => ({
  id,
  name,
  created_at: 0,
  state: online ? 'online' : 'offline',
  remote_addr: '203.0.113.7:50000',
  rate_bps: 0,
  used_month: 0,
  group_id: 'g-default',
  ...(info && { info: { ...info, public_host: `${name}.veil.example` } }),
});
const NODES: Node[] = [
  node('n-old', 'old-1', false, INFO),
  node('n-ams', 'ams-1', true, INFO),
  node('n-fra', 'fra-1', true, INFO),
];

const GROUPS: Group[] = [
  { id: 'g-default', name: 'default', nodes: 3, users: 1 },
  { id: 'g-family', name: 'family', nodes: 0, users: 0 },
];
const DEFAULTS: Defaults = { group_id: 'g-default', device_limit: 5 };
const DEVICES: Device[] = [
  {
    id: 'd-pixel',
    name: 'Pixel 8',
    first_seen: NOW - 86_400,
    last_seen: NOW - 180,
    last_node: 'n-ams',
  },
  {
    id: 'd-mac',
    name: 'MacBook',
    first_seen: NOW - 86_400,
    last_seen: NOW - 7200,
    last_node: 'n-fra',
  },
];

// Long enough to be shortened.
const LINK = 'veil://eyJzZXJ2ZXJzIjpbeyJ0eXBlIjoiaW4iXX0n-ams';
// A 1x1 PNG; the dialog reads the module count from its header.
const PNG =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAAAAAA6fptVAAAACklEQVR4nGNgAAAAAgABSK+kcQAAAABJRU5ErkJggg==';

const OVERVIEW: Overview = {
  users_total: 1,
  users_active: 1,
  users_with_quota: 1,
  users_at_quota: 0,
  bytes_used_month: 97 * GB,
  nodes_total: 3,
  nodes_online: 2,
  rate_bps: 0,
  rate_series: [],
};

type Seen = { method: string; url: string; body: unknown };

const server = setupServer();
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
beforeEach(() => {
  // The month in "used so far in December" comes from the clock.
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(NOW * 1000);
  useUi.setState({ signedIn: true, filter: '', dialog: null });
});
// Let refetches started by the last step land, so none is cut off when the server closes.
afterEach(async () => {
  await waitFor(() => expect((client?.isFetching() ?? 0) + (client?.isMutating() ?? 0)).toBe(0));
  server.resetHandlers();
  cleanup();
  vi.useRealTimers();
});
afterAll(() => server.close());

/** Serves the Users page plus the user writes, and records every request. */
function serve(users: User[] = [ALICE]) {
  const seen: Seen[] = [];
  let list = users;
  let devices = DEVICES;
  const record = async (request: Request) => {
    const text = await request.text();
    seen.push({
      method: request.method,
      url: request.url,
      body: text ? JSON.parse(text) : undefined,
    });
  };
  server.use(
    http.get('/api/users', () => HttpResponse.json(list)),
    http.get('/api/nodes', () => HttpResponse.json(NODES)),
    http.get('/api/overview', () => HttpResponse.json(OVERVIEW)),
    http.get('/api/groups', () => HttpResponse.json(GROUPS)),
    http.get('/api/defaults', () => HttpResponse.json(DEFAULTS)),
    http.get('/api/users/:id/devices', () => HttpResponse.json(devices)),
    http.delete('/api/users/:id/devices/:device', async ({ request, params }) => {
      await record(request);
      devices = devices.filter((d) => d.id !== params['device']);
      return new HttpResponse(null, { status: 204 });
    }),
    http.get('/api/users/:id/link', async ({ request }) => {
      await record(request);
      return HttpResponse.json({ link: LINK, qr_png: PNG });
    }),
    http.post('/api/users', async ({ request }) => {
      await record(request);
      list = [...list, NEW_USER];
      return HttpResponse.json(NEW_USER, { status: 201 });
    }),
    http.patch('/api/users/:id', async ({ request }) => {
      await record(request);
      return HttpResponse.json(ALICE);
    }),
    http.post('/api/users/:id/reset-key', async ({ request }) => {
      await record(request);
      return HttpResponse.json(ALICE);
    }),
    http.delete('/api/users/:id', async ({ request }) => {
      await record(request);
      list = list.filter((u) => !request.url.endsWith(u.id));
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return seen;
}

const writes = (seen: Seen[]) => seen.filter((s) => s.method !== 'GET');

let client: QueryClient | undefined;

function mount() {
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client = queries;
  const view = render(
    <QueryClientProvider client={queries}>
      <LocationProvider>
        <Users />
        <Dialogs />
      </LocationProvider>
    </QueryClientProvider>,
  );
  return { client: queries, ...view };
}

/** The open dialog, found by its accessible name. */
const dialog = (name: string | RegExp) => screen.findByRole('dialog', { name });
const alertDialog = (name: string | RegExp) => screen.findByRole('alertdialog', { name });
const nativeDialog = () => document.querySelector('dialog');

async function openRow(label: string) {
  const button = await screen.findByRole('button', { name: label });
  button.focus();
  fireEvent.click(button);
  return button;
}

/** The expiry day's input once its picker has loaded and is `disabled` or not. */
async function expiryField(form: HTMLElement, disabled: boolean) {
  const field = () => within(form).getByLabelText<HTMLInputElement>('Expiry date');
  await waitFor(() => {
    expect(form.querySelector('ui-date-picker')?.disabled).toBe(disabled);
    expect(field().disabled).toBe(disabled);
  });
  return field();
}

/** Picks "On" for the expiry and returns its day's input, ready to type in. */
function expiryOn(form: HTMLElement) {
  fireEvent.click(within(form).getByLabelText('On'));
  return expiryField(form, false);
}

/** A click that starts and ends on the backdrop (the <dialog> element itself). */
function clickBackdrop() {
  const el = nativeDialog();
  if (!el) throw new Error('no dialog');
  fireEvent.pointerDown(el);
  fireEvent.click(el);
}

/** What Escape does in a browser: a cancelable cancel event on the dialog. */
function pressEscape() {
  const el = nativeDialog();
  if (!el) throw new Error('no dialog');
  fireEvent(el, new Event('cancel', { cancelable: true }));
}

describe('Add user', () => {
  it('posts the name and the quota in bytes, then shows the new user their link', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const form = await dialog('Add user');
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'sasha-pixel' } });
    fireEvent.click(within(form).getByLabelText('Limit to'));
    fireEvent.input(within(form).getByLabelText('Quota in gigabytes'), { target: { value: '50' } });
    fireEvent.submit(form.querySelector('form') ?? form);

    await dialog('Link for sasha-pixel');
    expect(writes(seen)).toEqual([
      {
        method: 'POST',
        url: expect.stringMatching(/\/api\/users$/),
        body: { name: 'sasha-pixel', quota_bytes: 50 * GB },
      },
    ]);
  });

  it('keeps one dialog from Add user to the link, and Done returns focus to Add user', async () => {
    serve();
    mount();
    const opener = await screen.findByRole('button', { name: 'Add user' });
    opener.focus();
    fireEvent.click(opener);
    const form = await dialog('Add user');
    const native = nativeDialog();
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'sasha-pixel' } });
    fireEvent.submit(form.querySelector('form') ?? form);

    const link = await dialog('Link for sasha-pixel');
    expect(nativeDialog()).toBe(native);
    await within(link).findByText('veil://eyJz…-ams');
    fireEvent.click(within(link).getByRole('button', { name: 'Done' }));
    await waitFor(() => expect(nativeDialog()).toBeNull());
    expect(document.activeElement).toBe(opener);
  });

  it('sends the end of the day picked in the calendar, in UTC, as the expiry', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const form = await dialog('Add user');
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'sasha-pixel' } });
    await expiryOn(form);
    fireEvent.click(within(form).getByRole('button', { name: 'Choose date' }));
    fireEvent.click(await screen.findByRole('gridcell', { name: /^Saturday,? 12 December 2026$/ }));
    // Day first, in the panel's English.
    await waitFor(() =>
      expect(within(form).getByLabelText<HTMLInputElement>('Expiry date').value).toBe('12/12/2026'),
    );
    fireEvent.submit(form.querySelector('form') ?? form);

    await dialog('Link for sasha-pixel');
    expect(writes(seen)[0]?.body).toEqual({
      name: 'sasha-pixel',
      expires_at: Date.UTC(2026, 11, 12, 23, 59, 59) / 1000,
    });
  });

  it('picks the expiry with the keyboard', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const form = await dialog('Add user');
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'sasha-pixel' } });
    await expiryOn(form);
    // Alt+Down opens the calendar on today (6 December, or the 7th east of
    // UTC+10, in the local zone the calendar reads); Down moves a week on.
    const day = within(form).getByLabelText('Expiry date');
    fireEvent.keyDown(day, { key: 'ArrowDown', altKey: true });
    const today = await screen.findByRole('gridcell', { current: 'date' });
    await waitFor(() => expect(document.activeElement).toBe(today));
    const [y = 0, m = 0, d = 0] = (today.getAttribute('data-value') ?? '').split('-').map(Number);
    fireEvent.keyDown(today, { key: 'ArrowDown' });
    const next = document.activeElement;
    if (!(next instanceof HTMLElement)) throw new Error('no day in focus');
    expect(next.getAttribute('data-value')).toBe(
      new Date(Date.UTC(y, m - 1, d + 7)).toISOString().slice(0, 10),
    );
    fireEvent.keyDown(next, { key: 'Enter' });
    await waitFor(() => expect(within(form).queryByRole('grid')).toBeNull());
    fireEvent.submit(form.querySelector('form') ?? form);

    await dialog('Link for sasha-pixel');
    expect(writes(seen)[0]?.body).toEqual({
      name: 'sasha-pixel',
      expires_at: Date.UTC(y, m - 1, d + 7, 23, 59, 59) / 1000,
    });
  });

  it('takes a typed expiry once Enter commits it', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const form = await dialog('Add user');
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'sasha-pixel' } });
    const day = await expiryOn(form);
    // Day first: 13 December.
    fireEvent.input(day, { target: { value: '13/12/2026' } });
    fireEvent.keyDown(day, { key: 'Enter' });
    await waitFor(() => expect(day.value).toBe('13/12/2026'));
    fireEvent.submit(form.querySelector('form') ?? form);

    await dialog('Link for sasha-pixel');
    expect(writes(seen)[0]?.body).toEqual({
      name: 'sasha-pixel',
      expires_at: Date.UTC(2026, 11, 13, 23, 59, 59) / 1000,
    });
  });

  it('sends no expiry under "Never", whatever was typed under "On"', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const form = await dialog('Add user');
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'sasha-pixel' } });
    const day = await expiryOn(form);
    fireEvent.input(day, { target: { value: 'soon' } });
    fireEvent.keyDown(day, { key: 'Enter' });
    const picker = form.querySelector('ui-date-picker');
    await waitFor(() => expect(picker?.checkValidity()).toBe(false));

    fireEvent.click(within(form).getByLabelText('Never'));
    const off = await expiryField(form, true);
    expect(off.value).toBe('');
    fireEvent.submit(form.querySelector('form') ?? form);

    await dialog('Link for sasha-pixel');
    expect(writes(seen)[0]?.body).toEqual({ name: 'sasha-pixel' });
  });

  it('keeps the day under "Never" for a switch back to "On"', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const form = await dialog('Add user');
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'sasha-pixel' } });
    const day = await expiryOn(form);
    fireEvent.input(day, { target: { value: '13/12/2026' } });
    fireEvent.keyDown(day, { key: 'Enter' });
    await waitFor(() => expect(day.value).toBe('13/12/2026'));

    fireEvent.click(within(form).getByLabelText('Never'));
    expect((await expiryField(form, true)).value).toBe('13/12/2026');
    fireEvent.click(within(form).getByLabelText('On'));
    expect((await expiryField(form, false)).value).toBe('13/12/2026');
    fireEvent.submit(form.querySelector('form') ?? form);

    await dialog('Link for sasha-pixel');
    expect(writes(seen)[0]?.body).toEqual({
      name: 'sasha-pixel',
      expires_at: Date.UTC(2026, 11, 13, 23, 59, 59) / 1000,
    });
  });

  it('validates only what the operator chose to set, and needs a real name', async () => {
    serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const form = (await dialog('Add user')).querySelector('form');
    if (!form) throw new Error('no form');
    const name = within(form).getByLabelText<HTMLInputElement>('Name');

    fireEvent.input(name, { target: { value: '   ' } });
    expect(name.checkValidity()).toBe(false);
    fireEvent.input(name, { target: { value: 'sasha-pixel' } });
    // A figure that does not parse blocks "Limit to", but not once "No limit" is picked.
    fireEvent.input(within(form).getByLabelText('Quota in gigabytes'), {
      target: { value: 'ten' },
    });
    expect(form.checkValidity()).toBe(false);
    fireEvent.click(within(form).getByLabelText('No limit'));
    expect(form.checkValidity()).toBe(true);
    fireEvent.input(within(form).getByLabelText('Quota in gigabytes'), {
      target: { value: '1,5' },
    });
    expect(form.checkValidity()).toBe(true);
    // A figure too large to send is flagged in the field, not sent as "No limit".
    fireEvent.input(within(form).getByLabelText('Quota in gigabytes'), {
      target: { value: '9'.repeat(400) },
    });
    expect(form.checkValidity()).toBe(false);
  });

  it("shows the server's error in the dialog and keeps it open", async () => {
    serve();
    server.use(
      http.post('/api/users', () =>
        HttpResponse.json({ error: 'a user with this name already exists' }, { status: 409 }),
      ),
    );
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const form = await dialog('Add user');
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'alice' } });
    fireEvent.submit(form.querySelector('form') ?? form);

    expect(await within(form).findByText('a user with this name already exists')).toBeTruthy();
    expect(useUi.getState().dialog).toEqual({ kind: 'add-user' });
  });
});

describe('Link', () => {
  it('shows the shortened link and the QR code, never the full link, and copies the full link', async () => {
    serve();
    const { container } = mount();
    await openRow('Link for alice');
    const view = await dialog('Link for alice');
    const full = LINK;

    expect(await within(view).findByText('veil://eyJz…-ams')).toBeTruthy();
    const qr = within(view).getByRole('img', { name: 'QR code for alice' });
    expect(qr.getAttribute('src')).toBe(`data:image/png;base64,${PNG}`);
    expect(container.innerHTML).not.toContain(full);

    fireEvent.click(within(view).getByRole('button', { name: 'Copy link' }));
    // happy-dom's own clipboard: read back what Copy wrote.
    await waitFor(async () => expect(await navigator.clipboard.readText()).toBe(full));
    expect(await within(view).findByRole('button', { name: 'Copied' })).toBeTruthy();
    expect(container.innerHTML).not.toContain(full);
  });

  it('carries every node of the user, with no node to pick', async () => {
    const seen = serve();
    mount();
    await openRow('Link for alice');
    const view = await dialog('Link for alice');
    await within(view).findByText('veil://eyJz…-ams');
    expect(within(view).queryByRole('combobox')).toBeNull();
    expect(seen.map((s) => new URL(s.url).search)).toEqual(['']);
  });

  it("says why in place of the QR code when the user's groups have no nodes", async () => {
    serve();
    server.use(
      http.get('/api/users/:id/link', () =>
        HttpResponse.json({ error: 'no_nodes' }, { status: 409 }),
      ),
    );
    mount();
    await openRow('Link for alice');
    const view = await dialog('Link for alice');

    expect(await within(view).findByText("This user's groups have no nodes yet.")).toBeTruthy();
    expect(within(view).queryByRole('img')).toBeNull();
    expect(within(view).queryByRole('button', { name: 'Copy link' })).toBeNull();
  });

  it('drops the link from the cache once the dialog closes', async () => {
    serve();
    const { client } = mount();
    await openRow('Link for alice');
    const view = await dialog('Link for alice');
    await within(view).findByText('veil://eyJz…-ams');
    expect(client.getQueryCache().findAll({ queryKey: ['users', ALICE.id, 'link'] })).toHaveLength(
      1,
    );

    fireEvent.click(within(view).getByRole('button', { name: 'Done' }));
    await waitFor(() =>
      expect(
        client.getQueryCache().findAll({ queryKey: ['users', ALICE.id, 'link'] }),
      ).toHaveLength(0),
    );
  });
});

describe('Edit', () => {
  it('sends only the fields the operator changed', async () => {
    const seen = serve();
    mount();
    await openRow('Edit alice');
    const form = await dialog('Edit alice');
    expect(within(form).getByText('97.0 GB used so far in December')).toBeTruthy();

    fireEvent.click(within(form).getByLabelText('Disabled'));
    fireEvent.click(within(form).getByLabelText('No limit'));
    fireEvent.submit(form.querySelector('form') ?? form);

    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    expect(writes(seen)).toEqual([
      {
        method: 'PATCH',
        url: expect.stringContaining(`/api/users/${ALICE.id}`),
        body: { status: 'revoked', clear_quota: true },
      },
    ]);
  });

  it("does not undo another admin's change that a refresh brought in while it was open", async () => {
    const seen = serve();
    const { client } = mount();
    await openRow('Edit alice');
    const form = await dialog('Edit alice');

    // Another admin revokes alice and lifts her quota; the next poll shows it.
    server.use(
      http.get('/api/users', () =>
        HttpResponse.json([
          { ...ALICE, status: 'revoked', quota_bytes: 200 * GB, used_bytes: 98 * GB },
        ]),
      ),
    );
    await client.refetchQueries({ queryKey: ['users'] });
    await within(form).findByText('98.0 GB used so far in December');
    fireEvent.submit(form.querySelector('form') ?? form);

    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    expect(writes(seen)).toEqual([]);
  });

  it('resets the key only after confirmation, once, then offers the new link', async () => {
    const seen = serve();
    mount();
    await openRow('Edit alice');
    fireEvent.click(within(await dialog('Edit alice')).getByRole('button', { name: 'Reset key' }));

    let confirm = await alertDialog('Reset the key for alice?');
    expect(writes(seen)).toEqual([]);
    fireEvent.click(within(confirm).getByRole('button', { name: 'Cancel' }));
    fireEvent.click(within(await dialog('Edit alice')).getByRole('button', { name: 'Reset key' }));

    confirm = await alertDialog('Reset the key for alice?');
    fireEvent.click(within(confirm).getByRole('button', { name: 'Reset key' }));
    // The link for the new key; nothing is left in flight when the test ends.
    expect(
      await within(await dialog('Link for alice')).findByText('veil://eyJz…-ams'),
    ).toBeTruthy();
    expect(writes(seen)).toEqual([
      {
        method: 'POST',
        url: expect.stringContaining(`/api/users/${ALICE.id}/reset-key`),
        body: undefined,
      },
    ]);
  });
});

describe('Groups and devices', () => {
  it('starts a new user in the default group and sends the groups only once changed', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const form = await dialog('Add user');
    await waitFor(() =>
      expect(within(form).getByLabelText<HTMLInputElement>('default').checked).toBe(true),
    );
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'sasha-pixel' } });
    fireEvent.click(within(form).getByLabelText('family'));
    fireEvent.submit(form.querySelector('form') ?? form);

    await dialog('Link for sasha-pixel');
    expect(writes(seen)[0]?.body).toEqual({
      name: 'sasha-pixel',
      groups: ['g-default', 'g-family'],
    });
  });

  it('keeps the default group checked when the last group is unchecked, and leaves groups to the server', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add user' }));
    const form = await dialog('Add user');
    const fallback = await within(form).findByLabelText<HTMLInputElement>('default');
    await waitFor(() => expect(fallback.checked).toBe(true));
    fireEvent.click(fallback);
    expect(fallback.checked).toBe(true);
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'sasha-pixel' } });
    fireEvent.submit(form.querySelector('form') ?? form);

    await dialog('Link for sasha-pixel');
    expect(writes(seen)[0]?.body).toEqual({ name: 'sasha-pixel' });
  });

  it("sends the user's groups as PATCH {groups}", async () => {
    const seen = serve();
    mount();
    await openRow('Edit alice');
    const form = await dialog('Edit alice');
    fireEvent.click(await within(form).findByLabelText('default'));
    fireEvent.click(within(form).getByLabelText('family'));
    fireEvent.submit(form.querySelector('form') ?? form);

    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    expect(writes(seen)).toEqual([
      {
        method: 'PATCH',
        url: expect.stringContaining(`/api/users/${ALICE.id}`),
        body: { groups: ['g-family'] },
      },
    ]);
  });

  it('sends device_limit 0 for Unlimited', async () => {
    const seen = serve();
    mount();
    await openRow('Edit alice');
    const form = await dialog('Edit alice');
    expect(within(form).getByLabelText<HTMLInputElement>('Up to').checked).toBe(true);
    fireEvent.click(within(form).getByLabelText('Unlimited'));
    fireEvent.submit(form.querySelector('form') ?? form);

    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    expect(writes(seen).map((s) => s.body)).toEqual([{ device_limit: 0 }]);
  });

  it('sends clear_device_limit for Default, which shows the default limit', async () => {
    const seen = serve();
    mount();
    await openRow('Edit alice');
    const form = await dialog('Edit alice');
    fireEvent.click(await within(form).findByLabelText('Default (5)'));
    fireEvent.submit(form.querySelector('form') ?? form);

    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    expect(writes(seen).map((s) => s.body)).toEqual([{ clear_device_limit: true }]);
  });

  it('removes a device at once, and its row leaves the list', async () => {
    const seen = serve();
    mount();
    await openRow('Edit alice');
    const form = await dialog('Edit alice');
    const list = within(await within(form).findByRole('list', { name: 'Devices' }));
    expect(await list.findByText('Pixel 8')).toBeTruthy();
    const pixel = within(list.getByText('Pixel 8').closest('li') ?? document.body);
    expect(pixel.getByText('ams-1')).toBeTruthy();
    expect(pixel.getByText('3 min ago')).toBeTruthy();

    fireEvent.click(list.getByRole('button', { name: 'Remove Pixel 8' }));
    await waitFor(() => expect(list.queryByText('Pixel 8')).toBeNull());
    expect(list.getByText('MacBook')).toBeTruthy();
    expect(writes(seen).map((s) => [s.method, new URL(s.url).pathname])).toEqual([
      ['DELETE', `/api/users/${ALICE.id}/devices/d-pixel`],
    ]);
    expect(useUi.getState().dialog).toEqual({ kind: 'edit-user', id: ALICE.id });
  });

  it('says so when the devices cannot be loaded', async () => {
    serve();
    server.use(
      http.get('/api/users/:id/devices', () =>
        HttpResponse.json({ error: 'internal error' }, { status: 500 }),
      ),
    );
    mount();
    await openRow('Edit alice');
    const form = await dialog('Edit alice');
    expect(await within(form).findByText('internal error')).toBeTruthy();
    expect(within(form).queryByRole('list', { name: 'Devices' })).toBeNull();
  });

  it("keeps the device and shows the server's reason when removing fails", async () => {
    serve();
    server.use(
      http.delete('/api/users/:id/devices/:device', () =>
        HttpResponse.json({ error: 'internal error' }, { status: 500 }),
      ),
    );
    mount();
    await openRow('Edit alice');
    const form = await dialog('Edit alice');
    const list = within(await within(form).findByRole('list', { name: 'Devices' }));
    fireEvent.click(await list.findByRole('button', { name: 'Remove Pixel 8' }));

    expect(await list.findByText('internal error')).toBeTruthy();
    expect(list.getByText('Pixel 8')).toBeTruthy();
  });
});

describe('Delete', () => {
  it('deletes only after confirmation and shows the pending state', async () => {
    const seen = serve();
    let release = () => {};
    server.use(
      http.delete('/api/users/:id', async ({ request }) => {
        seen.push({ method: 'DELETE', url: request.url, body: undefined });
        await new Promise<void>((resolve) => (release = resolve));
        return new HttpResponse(null, { status: 204 });
      }),
    );
    mount();
    await openRow('Delete alice');
    const confirm = await alertDialog('Delete alice?');
    expect(confirm.textContent).toContain('This cannot be undone.');
    expect(writes(seen)).toEqual([]);

    fireEvent.click(within(confirm).getByRole('button', { name: 'Delete user' }));
    const pending = await within(confirm).findByRole('button', { name: 'Deleting' });
    expect(pending.hasAttribute('disabled')).toBe(true);
    release();

    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    expect(writes(seen).map((s) => [s.method, new URL(s.url).pathname])).toEqual([
      ['DELETE', `/api/users/${ALICE.id}`],
    ]);
  });
});

describe('Dialog', () => {
  it('closes on Escape and returns focus to the button that opened it', async () => {
    serve();
    mount();
    const opener = await openRow('Edit alice');
    const form = await dialog('Edit alice');
    within(form).getByLabelText('Disabled').focus();

    pressEscape();
    await waitFor(() => expect(nativeDialog()).toBeNull());
    expect(useUi.getState().dialog).toBeNull();
    expect(document.activeElement).toBe(opener);
  });

  it('is forgotten on sign-out, so it does not reopen after the next sign-in', () => {
    useUi.getState().openDialog({ kind: 'edit-user', id: ALICE.id });
    useUi.getState().setSignedIn(false);
    expect(useUi.getState().dialog).toBeNull();
  });

  it('unmounts when the browser closes it itself', async () => {
    serve();
    mount();
    const opener = await openRow('Edit alice');
    await dialog('Edit alice');

    // Chrome may ignore preventDefault on a repeated Escape and close the dialog on its own.
    nativeDialog()?.close();
    await waitFor(() => expect(nativeDialog()).toBeNull());
    expect(useUi.getState().dialog).toBeNull();
    expect(document.activeElement).toBe(opener);
  });

  it('ignores the close event of its previous showing after a quick reopen', async () => {
    serve();
    mount();
    await openRow('Edit alice');
    await dialog('Edit alice');
    const el = nativeDialog();
    if (!el) throw new Error('no dialog');

    // A browser delivers close as a later task: hold it back, as if it had not arrived yet.
    let late: Event | undefined;
    const holdBack = (event: Event) => {
      late = event;
      event.stopImmediatePropagation();
    };
    document.addEventListener('close', holdBack, { capture: true, once: true });
    // Not awaited: the reopen lands before the close transition's end unmounts the dialog.
    void act(() => useUi.getState().closeDialog());
    void act(() => useUi.getState().openDialog({ kind: 'edit-user', id: ALICE.id }));
    expect(late).toBeDefined();

    el.dispatchEvent(new Event('close'));
    expect(useUi.getState().dialog).toEqual({ kind: 'edit-user', id: ALICE.id });
  });

  it('closes forms and the link on a backdrop click, but not confirmations', async () => {
    serve();
    mount();
    await openRow('Edit alice');
    await dialog('Edit alice');
    clickBackdrop();
    await waitFor(() => expect(nativeDialog()).toBeNull());

    await openRow('Link for alice');
    await within(await dialog('Link for alice')).findByText('veil://eyJz…-ams');
    clickBackdrop();
    await waitFor(() => expect(nativeDialog()).toBeNull());

    fireEvent.click(screen.getByRole('button', { name: 'Add user' }));
    await dialog('Add user');
    clickBackdrop();
    await waitFor(() => expect(nativeDialog()).toBeNull());

    await openRow('Delete alice');
    await alertDialog('Delete alice?');
    clickBackdrop();
    expect(useUi.getState().dialog).toEqual({ kind: 'delete-user', id: ALICE.id });

    useUi.getState().openDialog({ kind: 'reset-key', id: ALICE.id });
    await alertDialog('Reset the key for alice?');
    clickBackdrop();
    expect(useUi.getState().dialog).toEqual({ kind: 'reset-key', id: ALICE.id });
  });
});
