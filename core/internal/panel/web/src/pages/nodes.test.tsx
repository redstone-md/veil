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

import type {
  Defaults,
  Group,
  JoinCommand,
  JoinedNode,
  Node,
  NodeInfo,
  Version,
} from '../api/types';
import { Dialogs } from '../dialogs/dialogs';
import { useUi } from '../state/ui';
import { choose, selectOf } from '../test/ui-sdk';
import { Nodes } from './nodes';

// 6 Dec 2026, 14:02 UTC: the moment of the approved mockups.
const NOW = Date.UTC(2026, 11, 6, 14, 2) / 1000;
const HOUR = 3600;
const GB = 1e9;

const info = (version: string, sessions: number, host: string, ports: string[]): NodeInfo => ({
  version,
  uptime_s: 3 * HOUR,
  sessions,
  public_host: host,
  static_pubkey_b64: 'k',
  transports: ports.map((p) => {
    const [type = '', port = ''] = p.split(' ');
    return { type, addr: `:${port}` };
  }),
});

const joined = (
  id: string,
  name: string,
  fields: Partial<JoinedNode> & Pick<JoinedNode, 'state'>,
): JoinedNode => ({
  id,
  name,
  created_at: NOW - 30 * 86_400,
  remote_addr: '203.0.113.7:50000',
  rate_bps: 0,
  used_month: 0,
  group_ids: ['g-default'],
  ...fields,
});

// The five nodes of docs/design/panel/nodes.html.
const NODES: Node[] = [
  joined('n-ams', 'ams-1', {
    state: 'online',
    last_poll: NOW - 3,
    info: info('v0.4.1', 4, 'nl1.veil.example', ['reality 443', 'wss 8443', 'quic 443']),
    rate_bps: 1_420_000,
    used_month: 812 * GB,
  }),
  joined('n-fra', 'fra-1', {
    state: 'online',
    last_poll: NOW - 2,
    info: info('v0.4.1', 2, 'de1.veil.example', ['reality 443', 'quic 443', 'masque 4433']),
    rate_bps: 710_000,
    used_month: 468 * GB,
  }),
  joined('n-hel', 'hel-1', {
    state: 'online',
    last_poll: NOW - 4,
    info: info('v0.4.0', 1, 'fi1.veil.example', ['reality 443', 'wss 8443']),
    rate_bps: 180_000,
    group_ids: ['g-edge'],
    used_month: 201 * GB,
  }),
  joined('n-ist', 'ist-1', {
    state: 'offline',
    last_poll: NOW - 2 * HOUR,
    info: info('v0.4.1', 0, 'tr1.veil.example', ['reality 443', 'quic 443']),
    used_month: 54.4 * GB,
  }),
  {
    id: 'join-waw',
    name: 'waw-1',
    state: 'waiting',
    expires_at: NOW + 23 * HOUR + 1800,
    group_ids: ['g-edge'],
  },
];

const GROUPS: Group[] = [
  { id: 'g-default', name: 'default', nodes: 3, users: 9 },
  { id: 'g-edge', name: 'edge', nodes: 1, users: 2 },
];
const DEFAULTS: Defaults = { group_id: 'g-default', device_limit: 0 };

const PANEL: Version = { version: 'v0.4.1', commit: '4c1e9a2', date: '2026-12-04T09:30:00Z' };

// Long enough to be shortened, and different each time a command is issued.
const tokenFor = (n: number) => `vjt1.eyJ1cmwiOiJodHRwczovL3BhbmVsLnZlaWwuZXhhbXBsZSJ9SECRET${n}`;
const commandFor = (token: string) => `veil serve --config /etc/veil/server.yaml --join ${token}`;

type Seen = { method: string; url: string; body: unknown };

const server = setupServer();
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
beforeEach(() => {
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

/** Serves the Nodes page and the node writes, and records every write. */
function serve(nodes: Node[] = NODES, panel: Version = PANEL) {
  const seen: Seen[] = [];
  let list = nodes;
  let issued = 0;
  const issue = (): JoinCommand => {
    const token = tokenFor(++issued);
    return { token, command: commandFor(token), expires_at: NOW + 24 * HOUR };
  };
  const record = async (request: Request) => {
    const text = await request.text();
    seen.push({
      method: request.method,
      url: request.url,
      body: text ? JSON.parse(text) : undefined,
    });
  };
  server.use(
    http.get('/api/nodes', () => HttpResponse.json(list)),
    http.get('/api/version', () => HttpResponse.json(panel)),
    http.get('/api/groups', () => HttpResponse.json(GROUPS)),
    http.get('/api/defaults', () => HttpResponse.json(DEFAULTS)),
    http.patch('/api/nodes/:id', async ({ request, params }) => {
      const { group_ids } = (await request.clone().json()) as { group_ids: string[] };
      await record(request);
      list = list.map((n) => (n.id === params['id'] ? { ...n, group_ids } : n));
      return HttpResponse.json(list.find((n) => n.id === params['id']));
    }),
    http.post('/api/nodes', async ({ request }) => {
      await record(request);
      return HttpResponse.json(issue(), { status: 201 });
    }),
    http.post('/api/nodes/:id/join-command', async ({ request }) => {
      await record(request);
      return HttpResponse.json(issue());
    }),
    http.delete('/api/nodes/:id', async ({ request, params }) => {
      await record(request);
      list = list.filter((n) => n.id !== params['id']);
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return seen;
}

let client: QueryClient | undefined;

function mount() {
  const queries = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client = queries;
  const view = render(
    <QueryClientProvider client={queries}>
      <LocationProvider>
        <Nodes />
        <Dialogs />
      </LocationProvider>
    </QueryClientProvider>,
  );
  return { client: queries, ...view };
}

const rows = () =>
  within(screen.getByRole('table', { name: 'Nodes' }))
    .getAllByRole('row')
    .slice(1);
const rowOf = (name: string) => {
  const row = rows().find((r) => within(r).queryByText(name, { selector: '.row-name' }));
  if (!row) throw new Error(`no row for ${name}`);
  return row;
};
const writes = (seen: Seen[]) => seen.filter((s) => s.method !== 'GET');

describe('Nodes page', () => {
  it("renders the mockup's five nodes with their health", async () => {
    serve();
    mount();
    await screen.findByText('ams-1');
    expect(
      rows().map((r) => within(r).getByText(/./, { selector: '.row-name' }).textContent),
    ).toEqual(['ams-1', 'fra-1', 'hel-1', 'ist-1', 'waw-1']);
    expect(screen.getByRole('columnheader', { name: 'Usage in December' })).toBeTruthy();

    const ams = within(rowOf('ams-1'));
    expect(ams.getByText('nl1.veil.example')).toBeTruthy();
    expect(ams.getByText('Online')).toBeTruthy();
    expect(ams.getByText('polled 3 s ago')).toBeTruthy();
    expect(ams.getByText('812 GB')).toBeTruthy();
    expect(await ams.findByText('default', { selector: '.grp span' })).toBeTruthy();
    expect(within(rowOf('hel-1')).getByText('edge', { selector: '.grp span' })).toBeTruthy();
    expect(ams.getByText('1.42', { selector: '.sr-only' })).toBeTruthy();
    expect(rowOf('ams-1').querySelector('.tports')?.textContent).toBe(
      'reality 443wss 8443quic 443',
    );

    const ist = within(rowOf('ist-1'));
    expect(ist.getByText('Offline')).toBeTruthy();
    expect(ist.getByText('for 2 h')).toBeTruthy();
    expect(ist.getByText('54.4 GB')).toBeTruthy();

    const waw = within(rowOf('waw-1'));
    expect(waw.getByText('No host yet')).toBeTruthy();
    expect(waw.queryByRole('combobox')).toBeNull();
    expect(waw.getByText('Waiting for first connection')).toBeTruthy();
    expect(waw.getByText('join token expires in 23 h')).toBeTruthy();
    expect(waw.getByRole('button', { name: 'New join command for waw-1' })).toBeTruthy();
    expect(ams.queryByRole('button', { name: /New join command/ })).toBeNull();

    const panel = within(screen.getByRole('region', { name: 'Panel' }));
    expect(await panel.findByText('v0.4.1')).toBeTruthy();
    expect(panel.getByText('4c1e9a2')).toBeTruthy();
    expect(panel.getByText('4 Dec 2026')).toBeTruthy();
  });

  it('flags a node older than the panel', async () => {
    serve();
    mount();
    expect(
      await within(await screen.findByRole('table')).findByText('older than the panel'),
    ).toBeTruthy();
    expect(within(rowOf('hel-1')).getByText('older than the panel')).toBeTruthy();
    expect(within(rowOf('ams-1')).queryByText('older than the panel')).toBeNull();
  });

  it('flags nothing when the panel is a dev build', async () => {
    serve(NODES, { version: 'dev', commit: 'unknown', date: 'unknown' });
    mount();
    const panel = within(await screen.findByRole('region', { name: 'Panel' }));
    expect(await panel.findByText('dev')).toBeTruthy();
    expect(screen.queryByText('older than the panel')).toBeNull();
  });

  it('explains an empty list', async () => {
    serve([]);
    mount();
    expect(await screen.findByRole('heading', { name: 'No nodes yet' })).toBeTruthy();
    expect(
      screen.getByText(
        'A node is a Veil server that users connect through. Add one here, then run the join command on its host.',
      ),
    ).toBeTruthy();
  });

  it('says so when the panel never answered, and keeps saying so while retrying', async () => {
    serve();
    server.use(http.get('/api/nodes', () => new HttpResponse(null, { status: 502 })));
    mount();
    const notice = await screen.findByRole('status');
    expect(within(notice).getByText('The panel is not answering.')).toBeTruthy();

    let answer = () => {};
    const answered = new Promise<void>((resolve) => (answer = resolve));
    server.use(
      http.get('/api/nodes', async () => {
        await answered;
        return HttpResponse.json(NODES);
      }),
    );
    fireEvent.click(within(notice).getByRole('button', { name: 'Retry' }));
    expect(await within(notice).findByRole('button', { name: 'Retrying' })).toBeTruthy();
    // Still there once the refetch has started and the page has rendered it.
    await waitFor(() => expect(client?.isFetching()).toBe(1));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(screen.getByRole('status')).toBe(notice);
    answer();
    await screen.findByText('ams-1');
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('leaves the rows alone when a refetch changes nothing', async () => {
    // Observes Preact's diff hook (calls through) and counts real renders of
    // the row function; a memo bail-out does not render it.
    const diffed = vi.spyOn(options, 'diffed');
    const rowRenders = () =>
      diffed.mock.calls.filter(
        ([vnode]) => typeof vnode.type === 'function' && vnode.type.name === 'NodeRow',
      ).length;
    try {
      serve();
      const { client: queries } = mount();
      await screen.findByText('ams-1');
      await screen.findByText('older than the panel');
      const settled = rowRenders();
      expect(settled).toBeGreaterThan(0);

      await queries.refetchQueries({ queryKey: ['nodes'] }); // identical list
      expect(rowRenders()).toBe(settled);

      server.use(
        http.get('/api/nodes', () =>
          HttpResponse.json(
            NODES.map((n) => (n.id === 'n-ams' ? { ...n, rate_bps: 2_000_000 } : n)),
          ),
        ),
      );
      await queries.refetchQueries({ queryKey: ['nodes'] }); // one node moved
      // Exactly one more: the identical refetch above rendered no row either.
      await waitFor(() => expect(rowRenders()).toBe(settled + 1));
      expect(await screen.findByText('2.00', { selector: '.sr-only' })).toBeTruthy();
    } finally {
      diffed.mockRestore();
    }
  });
});

describe('Add node', () => {
  it('creates a join command, shows it shortened and copies it whole', async () => {
    const seen = serve();
    const { container } = mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add node' }));
    const form = await screen.findByRole('dialog', { name: 'Add node' });
    const native = document.querySelector('dialog');
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: ' waw-2 ' } });
    await waitFor(() =>
      expect(selectOf(within(form).getByLabelText('Group')).value).toBe('g-default'),
    );
    expect(within(form).getByRole('combobox', { name: 'Group' }).textContent).toBe('default');
    fireEvent.click(within(form).getByRole('button', { name: 'Create join command' }));

    const copy = await within(form).findByRole('button', { name: 'Copy command' });
    expect(writes(seen)).toEqual([
      {
        method: 'POST',
        url: expect.stringMatching(/\/api\/nodes$/),
        body: { name: 'waw-2', group_id: 'g-default' },
      },
    ]);
    // Step 2 slides in inside the same dialog, and focus moves to its Copy button.
    expect(document.querySelector('dialog')).toBe(native);
    await waitFor(() => expect(document.activeElement).toBe(copy));
    expect(form.querySelector('form')?.inert).toBe(true);
    expect(within(form).getByText('waw-2')).toBeTruthy();
    const token = tokenFor(1);
    expect(form.querySelector('.cmd')?.textContent).toBe(
      'veil serve --config /etc/veil/server.yaml --join vjt1.eyJ…RET1',
    );
    expect(container.ownerDocument.body.innerHTML).not.toContain(token);
    expect(
      within(form).getByText(
        'The token works once and expires in 24 hours. The node shows up in the list when it connects.',
      ),
    ).toBeTruthy();

    fireEvent.click(copy);
    // happy-dom's own clipboard: read back what Copy wrote.
    await waitFor(async () => expect(await navigator.clipboard.readText()).toBe(commandFor(token)));
    expect(await within(form).findByRole('button', { name: 'Copied' })).toBeTruthy();
    expect(container.ownerDocument.body.innerHTML).not.toContain(token);

    fireEvent.click(within(form).getByRole('button', { name: 'Done' }));
    expect(useUi.getState().dialog).toBeNull();
  });

  it('requires a group', async () => {
    const seen = serve();
    // The default group has not loaded, so nothing is picked yet.
    let release = () => {};
    const held = new Promise<void>((resolve) => (release = resolve));
    server.use(
      http.get('/api/defaults', async () => {
        await held;
        return HttpResponse.json(DEFAULTS);
      }),
    );
    try {
      mount();
      fireEvent.click(await screen.findByRole('button', { name: 'Add node' }));
      const form = await screen.findByRole('dialog', { name: 'Add node' });
      fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'waw-2' } });
      const group = within(form).getByLabelText('Group');
      await within(form).findByRole('option', { name: 'edge', hidden: true });
      expect(selectOf(group).value).toBeNull();
      expect(group.textContent).toBe('–');
      expect(selectOf(group).checkValidity()).toBe(false);
      fireEvent.submit(form.querySelector('form') ?? form);
      expect(writes(seen)).toEqual([]);

      await choose(group, 'edge');
      fireEvent.submit(form.querySelector('form') ?? form);
      await within(form).findByRole('button', { name: 'Copy command' });
      expect(writes(seen).map((s) => s.body)).toEqual([{ name: 'waw-2', group_id: 'g-edge' }]);
    } finally {
      // A held fetch would keep the afterEach waiting.
      release();
    }
  });

  it('picks the group with the keyboard', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add node' }));
    const form = await screen.findByRole('dialog', { name: 'Add node' });
    fireEvent.input(within(form).getByLabelText('Name'), { target: { value: 'waw-2' } });
    const group = within(form).getByLabelText('Group');
    await waitFor(() => expect(selectOf(group).value).toBe('g-default'));

    // Arrow down opens the list on the picked group; the next one is edge.
    group.focus();
    fireEvent.keyDown(group, { key: 'ArrowDown' });
    const current = await screen.findByRole('option', { name: 'default' });
    await waitFor(() => expect(document.activeElement).toBe(current));
    fireEvent.keyDown(current, { key: 'ArrowDown' });
    const edge = screen.getByRole('option', { name: 'edge' });
    expect(document.activeElement).toBe(edge);
    fireEvent.keyDown(edge, { key: 'Enter' });
    await waitFor(() => expect(group.textContent).toBe('edge'));
    expect(document.activeElement).toBe(group);

    fireEvent.submit(form.querySelector('form') ?? form);
    await within(form).findByRole('button', { name: 'Copy command' });
    expect(writes(seen).map((s) => s.body)).toEqual([{ name: 'waw-2', group_id: 'g-edge' }]);
  });

  it('issues a new join command for a waiting node and shows it in step 2', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'New join command for waw-1' }));
    const step2 = await screen.findByRole('dialog', { name: 'Add node' });
    const copy = await within(step2).findByRole('button', { name: 'Copy command' });
    await waitFor(() => expect(document.activeElement).toBe(copy));
    expect(writes(seen)).toEqual([
      {
        method: 'POST',
        url: expect.stringMatching(/\/api\/nodes\/join-waw\/join-command$/),
        body: undefined,
      },
    ]);
    expect(within(step2).getByText('waw-1')).toBeTruthy();
    expect(step2.querySelector('.cmd')?.textContent).toContain('--join vjt1.eyJ…RET1');

    fireEvent.click(copy);
    await waitFor(async () =>
      expect(await navigator.clipboard.readText()).toBe(commandFor(tokenFor(1))),
    );
  });
});

describe('Node groups', () => {
  it('puts a node in a second group from its row', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Groups of ams-1' }));
    const dialog = await screen.findByRole('dialog', { name: 'Groups of ams-1' });
    expect(
      (await within(dialog).findByRole<HTMLInputElement>('checkbox', { name: 'default' })).checked,
    ).toBe(true);
    fireEvent.click(within(dialog).getByRole('checkbox', { name: 'edge' }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));

    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    expect(writes(seen)).toEqual([
      {
        method: 'PATCH',
        url: expect.stringMatching(/\/api\/nodes\/n-ams$/),
        body: { group_ids: ['g-default', 'g-edge'] },
      },
    ]);
    expect(await within(rowOf('ams-1')).findByText('default, edge')).toBeTruthy();
  });

  it('keeps the last group checked', async () => {
    serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Groups of ams-1' }));
    const dialog = await screen.findByRole('dialog', { name: 'Groups of ams-1' });
    const only = await within(dialog).findByRole<HTMLInputElement>('checkbox', { name: 'default' });
    expect(only.checked && only.disabled).toBe(true);
  });

  it('shows why a change was refused and keeps the dialog open', async () => {
    serve();
    server.use(
      http.patch('/api/nodes/:id', () =>
        HttpResponse.json({ error: 'unknown_group' }, { status: 400 }),
      ),
    );
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Groups of ams-1' }));
    const dialog = await screen.findByRole('dialog', { name: 'Groups of ams-1' });
    fireEvent.click(await within(dialog).findByRole('checkbox', { name: 'edge' }));
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByText('That group no longer exists.')).toBeTruthy();
  });

  it("shows a waiting node's group, which cannot change yet", async () => {
    serve();
    mount();
    const waw = within(await screen.findByText('waw-1').then(() => rowOf('waw-1')));
    expect(await waw.findByText('edge')).toBeTruthy();
    expect(waw.queryByRole('button', { name: 'Groups of waw-1' })).toBeNull();
  });
});

describe('Remove node', () => {
  it('asks first, then removes the node once', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Remove ist-1' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Remove ist-1?' });
    expect(
      within(confirm).getByText(
        'The node stops getting user changes and keeps serving the users it has. To bring it back, add it again and restart the node with the new join command.',
      ),
    ).toBeTruthy();
    expect(writes(seen)).toEqual([]);

    fireEvent.click(within(confirm).getByRole('button', { name: 'Remove node' }));
    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    expect(writes(seen)).toEqual([
      { method: 'DELETE', url: expect.stringMatching(/\/api\/nodes\/n-ist$/), body: undefined },
    ]);
    await waitFor(() => expect(screen.queryByText('ist-1')).toBeNull());
  });

  it('starts clean when the confirmation switches to another node', async () => {
    serve();
    server.use(
      http.delete('/api/nodes/:id', () =>
        HttpResponse.json({ error: 'node is busy' }, { status: 409 }),
      ),
    );
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Remove ist-1' }));
    const first = await screen.findByRole('alertdialog', { name: 'Remove ist-1?' });
    fireEvent.click(within(first).getByRole('button', { name: 'Remove node' }));
    expect(await within(first).findByText('node is busy')).toBeTruthy();

    const waw = NODES.find((n) => n.id === 'join-waw');
    if (!waw) throw new Error('fixture has no waiting node');
    useUi.getState().openDialog({ kind: 'remove-node', node: waw });
    const second = await screen.findByRole('alertdialog', { name: 'Remove waw-1?' });
    expect(within(second).queryByText('node is busy')).toBeNull();
  });

  it('says a waiting node loses its join command', async () => {
    serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Remove waw-1' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Remove waw-1?' });
    expect(within(confirm).getByText('Its join command stops working.')).toBeTruthy();
  });
});
