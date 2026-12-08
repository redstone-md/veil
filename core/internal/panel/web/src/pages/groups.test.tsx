import { QueryClient, QueryClientProvider } from '@tanstack/preact-query';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact';
import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { LocationProvider } from 'preact-iso';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vite-plus/test';

import type { Defaults, Group } from '../api/types';
import { Dialogs } from '../dialogs/dialogs';
import { useUi } from '../state/ui';
import { choose, selectOf } from '../test/ui-sdk';
import { Groups } from './groups';

const GROUPS: Group[] = [
  { id: 'g-default', name: 'default', nodes: 2, users: 5 },
  { id: 'g-family', name: 'family', nodes: 1, users: 3 },
  { id: 'g-spare', name: 'spare', nodes: 0, users: 0 },
];
const DEFAULTS: Defaults = { group_id: 'g-default', device_limit: 3 };

type Seen = { method: string; url: string; body: unknown };

const server = setupServer();
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
beforeEach(() => useUi.setState({ signedIn: true, filter: '', dialog: null }));
// Let refetches started by the last step land, so none is cut off when the server closes.
afterEach(async () => {
  await waitFor(() => expect((client?.isFetching() ?? 0) + (client?.isMutating() ?? 0)).toBe(0));
  server.resetHandlers();
  cleanup();
});
afterAll(() => server.close());

/** Serves the Groups page and the group and defaults writes, and records every write. */
function serve() {
  const seen: Seen[] = [];
  let list = GROUPS;
  let defaults = DEFAULTS;
  const record = async (request: Request) => {
    const text = await request.text();
    const body: unknown = text ? JSON.parse(text) : undefined;
    seen.push({ method: request.method, url: request.url, body });
    return body;
  };
  server.use(
    http.get('/api/groups', () => HttpResponse.json(list)),
    http.get('/api/defaults', () => HttpResponse.json(defaults)),
    http.post('/api/groups', async ({ request }) => {
      const { name } = (await record(request)) as { name: string };
      const created = { id: 'g-new', name, nodes: 0, users: 0 };
      list = [...list, created];
      return HttpResponse.json(created, { status: 201 });
    }),
    http.patch('/api/groups/:id', async ({ request, params }) => {
      const { name } = (await record(request)) as { name: string };
      list = list.map((g) => (g.id === params['id'] ? { ...g, name } : g));
      return HttpResponse.json({ id: params['id'], name });
    }),
    http.delete('/api/groups/:id', async ({ request, params }) => {
      await record(request);
      const group = list.find((g) => g.id === params['id']);
      if (group && group.nodes + group.users > 0) {
        return HttpResponse.json({ error: 'group_not_empty' }, { status: 409 });
      }
      list = list.filter((g) => g.id !== params['id']);
      return new HttpResponse(null, { status: 204 });
    }),
    http.put('/api/defaults', async ({ request }) => {
      defaults = (await record(request)) as Defaults;
      return HttpResponse.json(defaults);
    }),
  );
  return seen;
}

let client: QueryClient | undefined;

function mount() {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <LocationProvider>
        <Groups />
        <Dialogs />
      </LocationProvider>
    </QueryClientProvider>,
  );
}

const rows = () =>
  within(screen.getByRole('table', { name: 'Groups' }))
    .getAllByRole('row')
    .slice(1);
const rowOf = (name: string) => {
  const row = rows().find((r) => within(r).queryByText(name, { selector: '.row-name' }));
  if (!row) throw new Error(`no row for ${name}`);
  return row;
};
const writes = (seen: Seen[]) => seen.filter((s) => s.method !== 'GET');

describe('Groups page', () => {
  it('lists the groups with their node and user counts', async () => {
    serve();
    mount();
    await screen.findByText('family');
    expect(screen.getByRole('heading', { name: /^Groups/ }).textContent).toBe('Groups 3');
    expect(rows().map((r) => [...r.querySelectorAll('.cell')].map((c) => c.textContent))).toEqual([
      ['default', '2', '5', ''],
      ['family', '1', '3', ''],
      ['spare', '0', '0', ''],
    ]);
  });

  it("refuses to delete a group that still has nodes or users, with the server's reason", async () => {
    const seen = serve();
    mount();
    await screen.findByText('family');
    fireEvent.click(within(rowOf('family')).getByRole('button', { name: 'Delete family' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete family?' });
    expect(writes(seen)).toEqual([]);

    fireEvent.click(within(confirm).getByRole('button', { name: 'Delete group' }));
    expect(
      await within(confirm).findByText(
        'Only an empty group can be deleted. Move its nodes and users to other groups first.',
      ),
    ).toBeTruthy();
    expect(useUi.getState().dialog).toMatchObject({ kind: 'delete-group' });
    expect(rowOf('family')).toBeTruthy();
  });

  it('deletes an empty group after confirmation', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Delete spare' }));
    const confirm = await screen.findByRole('alertdialog', { name: 'Delete spare?' });
    fireEvent.click(within(confirm).getByRole('button', { name: 'Delete group' }));

    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    expect(writes(seen).map((s) => [s.method, new URL(s.url).pathname])).toEqual([
      ['DELETE', '/api/groups/g-spare'],
    ]);
    await waitFor(() => expect(screen.queryByText('spare')).toBeNull());
  });

  it('adds and renames a group', async () => {
    const seen = serve();
    mount();
    fireEvent.click(await screen.findByRole('button', { name: 'Add group' }));
    const add = await screen.findByRole('dialog', { name: 'Add group' });
    fireEvent.input(within(add).getByLabelText('Name'), { target: { value: ' work ' } });
    fireEvent.submit(add.querySelector('form') ?? add);
    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    await screen.findByText('work');

    fireEvent.click(screen.getByRole('button', { name: 'Rename family' }));
    const rename = await screen.findByRole('dialog', { name: 'Rename family' });
    const name = within(rename).getByLabelText<HTMLInputElement>('Name');
    expect(name.value).toBe('family');
    fireEvent.input(name, { target: { value: 'relatives' } });
    fireEvent.submit(rename.querySelector('form') ?? rename);
    await screen.findByText('relatives');

    expect(writes(seen)).toEqual([
      { method: 'POST', url: expect.stringMatching(/\/api\/groups$/), body: { name: 'work' } },
      {
        method: 'PATCH',
        url: expect.stringMatching(/\/api\/groups\/g-family$/),
        body: { name: 'relatives' },
      },
    ]);
  });

  it('shows the defaults and saves them from their dialog', async () => {
    const seen = serve();
    mount();
    const region = within(await screen.findByRole('region', { name: 'Defaults' }));
    expect(await region.findByText('default')).toBeTruthy();
    expect(region.getByText('3 per user')).toBeTruthy();

    fireEvent.click(region.getByRole('button', { name: 'Edit defaults' }));
    const form = await screen.findByRole('dialog', { name: 'Edit defaults' });
    const group = within(form).getByLabelText('Group for new users');
    await waitFor(() => expect(selectOf(group).value).toBe('g-default'));
    expect(within(form).getByLabelText<HTMLInputElement>('Number of devices').value).toBe('3');
    expect(within(form).queryByLabelText(/^Default/)).toBeNull();

    await choose(group, 'family');
    fireEvent.click(within(form).getByLabelText('Unlimited'));
    fireEvent.submit(form.querySelector('form') ?? form);

    await waitFor(() => expect(useUi.getState().dialog).toBeNull());
    expect(writes(seen)).toEqual([
      {
        method: 'PUT',
        url: expect.stringMatching(/\/api\/defaults$/),
        body: { group_id: 'g-family', device_limit: 0 },
      },
    ]);
    expect(await region.findByText('Unlimited')).toBeTruthy();
    expect(region.getByText('family')).toBeTruthy();
  });
});
