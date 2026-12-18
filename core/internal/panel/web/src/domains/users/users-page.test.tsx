import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { toast } from 'sonner';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vite-plus/test';

import type { User } from '@/shared/api/types';
import { Toaster } from '@/shared/ui/sonner';
import { meHandler, mockApi, renderApp } from '@/test/render';

import { UsersPage } from './users-page';

const server = mockApi();

const user = (id: string, name: string, status: User['status'], tags: string[] = []): User => ({
  id,
  name,
  workspace: 'default',
  created_at: 0,
  used_bytes: 0,
  status,
  usage_by_node: [],
  groups: ['g1'],
  device_limit: null,
  effective_device_limit: 0,
  devices: 0,
  note: '',
  tags,
  reset_strategy: 'month',
});

const USERS = [
  user('00000001', 'alice', 'active', ['vip']),
  user('00000002', 'bob', 'quota_exceeded'),
  user('00000003', 'carol', 'active', ['vip', 'family']),
];

type Bulk = { action: string; ids: string[]; patch?: unknown };

let patches: { id: string; body: unknown }[];
let bulks: Bulk[];
let imports: { dry_run: boolean }[];

beforeEach(() => {
  patches = [];
  bulks = [];
  imports = [];
  server.use(
    http.get('/api/users', () => HttpResponse.json(USERS)),
    http.get('/api/groups', () =>
      HttpResponse.json([{ id: 'g1', name: 'Home', workspace: 'default', nodes: 1, users: 3 }]),
    ),
    http.get('/api/nodes', () => HttpResponse.json([])),
    http.patch('/api/users/:id', async ({ params, request }) => {
      patches.push({ id: String(params.id), body: await request.json() });
      return HttpResponse.json(USERS.find((u) => u.id === params.id));
    }),
    http.post('/api/users/bulk', async ({ request }) => {
      const body = (await request.json()) as Bulk;
      bulks.push(body);
      return HttpResponse.json({ results: body.ids.map((id) => ({ id })) });
    }),
    http.post('/api/users/import', async ({ request }) => {
      const body = (await request.json()) as { dry_run: boolean };
      imports.push(body);
      return HttpResponse.json({
        dry_run: body.dry_run,
        created: body.dry_run ? 0 : 1,
        rows: [
          { row: 1, name: 'dave', id: body.dry_run ? undefined : 'd1' },
          { row: 2, name: 'alice', error: 'duplicate_name' },
        ],
      });
    }),
  );
});

afterEach(() => vi.restoreAllMocks());

describe('UsersPage', () => {
  it('shows only the users of the status in the URL', async () => {
    renderApp(<UsersPage />, '/users?status=quota_exceeded');
    expect(await screen.findByText('bob')).toBeTruthy();
    expect(screen.queryByText('alice')).toBeNull();
    expect(screen.queryByText('carol')).toBeNull();
  });

  it('shows every user when the status in the URL is not one it knows', async () => {
    renderApp(<UsersPage />, '/users?status=bogus');
    expect(await screen.findByText('alice')).toBeTruthy();
    expect(screen.getByText('bob')).toBeTruthy();
    expect(screen.getByRole('radio', { name: 'All' }).getAttribute('aria-checked')).toBe('true');
  });

  it('disables every selected user in one action', async () => {
    renderApp(<UsersPage />, '/users');
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select alice' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select carol' }));
    const bar = screen.getByText('2 selected').parentElement!;
    fireEvent.click(within(bar).getByRole('button', { name: 'Disable' }));
    await waitFor(() => expect(bulks).toHaveLength(1));
    expect(bulks[0]).toEqual({
      action: 'patch',
      ids: ['00000001', '00000003'],
      patch: { status: 'revoked' },
    });
    expect(patches).toEqual([]);
  });

  it('extends every selected user by 30 days in one request', async () => {
    renderApp(<UsersPage />, '/users');
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select alice' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select carol' }));
    const bar = screen.getByText('2 selected').parentElement!;
    fireEvent.click(within(bar).getByRole('button', { name: 'Extend 30 days' }));
    await waitFor(() => expect(bulks).toHaveLength(1));
    expect(bulks[0]).toEqual({ action: 'extend', ids: ['00000001', '00000003'], days: 30 });
    expect(patches).toEqual([]);
  });

  it('adds a tag to every selected user in one request', async () => {
    renderApp(<UsersPage />, '/users');
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select alice' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select carol' }));
    const bar = screen.getByText('2 selected').parentElement!;
    fireEvent.click(within(bar).getByRole('button', { name: 'Add tag' }));
    fireEvent.change(await screen.findByRole('textbox', { name: 'Tag' }), {
      target: { value: ' beta ' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    await waitFor(() => expect(bulks).toHaveLength(1));
    expect(bulks[0]).toEqual({ action: 'add_tags', ids: ['00000001', '00000003'], tags: ['beta'] });
    expect(patches).toEqual([]);
  });

  it('acts only on the selected users the filters still show', async () => {
    renderApp(<UsersPage />, '/users');
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select alice' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select carol' }));
    fireEvent.change(screen.getByLabelText('Search users'), { target: { value: 'car' } });
    await waitFor(() => expect(screen.queryByText('alice')).toBeNull());
    const bar = screen.getByText('1 selected').parentElement!;
    fireEvent.click(within(bar).getByRole('button', { name: 'Disable' }));
    await waitFor(() => expect(bulks).toHaveLength(1));
    expect(bulks[0]?.ids).toEqual(['00000003']);
  });

  it('reports who a bulk action reached and keeps only the refused selected', async () => {
    let lists = 0;
    server.use(
      http.get('/api/users', () => {
        lists++;
        return HttpResponse.json(USERS);
      }),
      http.post('/api/users/bulk', async ({ request }) => {
        const { ids } = (await request.json()) as Bulk;
        return HttpResponse.json({
          results: ids.map((id) => (id === '00000003' ? { id, code: 'not_found' } : { id })),
        });
      }),
    );
    renderApp(
      <>
        <UsersPage />
        <Toaster />
      </>,
      '/users',
    );
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select alice' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select carol' }));
    const listed = lists;
    fireEvent.click(
      within(screen.getByText('2 selected').parentElement!).getByRole('button', {
        name: 'Disable',
      }),
    );
    expect(await screen.findByText('Disabled: 1 user')).toBeTruthy();
    expect(await screen.findByText('1 user refused: Disabled')).toBeTruthy();
    expect(
      await screen.findByText('carol: It no longer exists or is outside your workspaces.'),
    ).toBeTruthy();
    expect(screen.getByText('1 selected')).toBeTruthy();
    await waitFor(() => expect(lists).toBeGreaterThan(listed));
  });

  it('reports a bulk action that takes every selected user out of the filter', async () => {
    let served = USERS;
    let refreshed = () => {};
    const refetched = new Promise<void>((resolve) => (refreshed = resolve));
    server.use(
      http.get('/api/users', () => {
        if (served !== USERS) refreshed();
        return HttpResponse.json(served);
      }),
      // Answers after the refreshed list, which no longer shows the selection.
      http.get('/api/groups', async () => {
        if (served !== USERS) {
          await refetched;
          await new Promise((r) => setTimeout(r, 50));
        }
        return HttpResponse.json([
          { id: 'g1', name: 'Home', workspace: 'default', nodes: 1, users: 3 },
        ]);
      }),
      http.post('/api/users/bulk', async ({ request }) => {
        const { ids } = (await request.json()) as Bulk;
        served = served.map((u) => (ids.includes(u.id) ? { ...u, status: 'revoked' } : u));
        return HttpResponse.json({ results: ids.map((id) => ({ id })) });
      }),
    );
    renderApp(
      <>
        <UsersPage />
        <Toaster />
      </>,
      '/users?status=active',
    );
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select alice' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select carol' }));
    fireEvent.click(
      within(screen.getByText('2 selected').parentElement!).getByRole('button', {
        name: 'Disable',
      }),
    );
    expect(await screen.findByText('Disabled: 2 users')).toBeTruthy();
    fireEvent.click(screen.getByRole('radio', { name: 'All' }));
    expect(await screen.findByText('alice')).toBeTruthy();
    expect(screen.queryByText('2 selected')).toBeNull();
  });

  it('shows only the users with the tag in the URL', async () => {
    renderApp(<UsersPage />, '/users?tag=family');
    expect(await screen.findByText('carol')).toBeTruthy();
    expect(screen.queryByText('alice')).toBeNull();
    expect(screen.queryByText('bob')).toBeNull();
  });

  it('checks an import file before creating its users', async () => {
    renderApp(<UsersPage />, '/users');
    fireEvent.click(await screen.findByRole('button', { name: 'Import' }));
    const file = new File(['name\ndave\nalice\n'], 'users.csv', { type: 'text/csv' });
    fireEvent.change(screen.getByLabelText('CSV or JSON file'), { target: { files: [file] } });
    expect(await screen.findByText('A user with this name already exists.')).toBeTruthy();
    expect(imports).toEqual([{ format: 'csv', data: 'name\ndave\nalice\n', dry_run: true }]);
    fireEvent.click(screen.getByRole('button', { name: 'Import 1 user' }));
    await waitFor(() => expect(imports).toHaveLength(2));
    expect(imports[1]).toMatchObject({ dry_run: false });
  });

  it('keeps the import open with the rows the import itself refused', async () => {
    server.use(
      http.post('/api/users/import', async ({ request }) => {
        const body = (await request.json()) as { dry_run: boolean };
        return HttpResponse.json({
          dry_run: body.dry_run,
          created: body.dry_run ? 0 : 1,
          rows: [
            { row: 1, name: 'dave', id: body.dry_run ? undefined : 'd1' },
            body.dry_run
              ? { row: 2, name: 'erin' }
              : { row: 2, name: 'erin', error: 'workspace_user_limit' },
          ],
        });
      }),
    );
    renderApp(<UsersPage />, '/users');
    fireEvent.click(await screen.findByRole('button', { name: 'Import' }));
    const file = new File(['name\ndave\nerin\n'], 'users.csv', { type: 'text/csv' });
    fireEvent.change(screen.getByLabelText('CSV or JSON file'), { target: { files: [file] } });
    // The report is announced from a live region that outlives the switch to the result.
    const region = (await screen.findByText('2 of 2 users ready to import')).closest('[aria-live]');
    expect(region).not.toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Import 2 users' }));
    expect(await screen.findByText('This workspace has reached its user limit.')).toBeTruthy();
    expect(screen.getByText('Imported 1 of 2 users').closest('[aria-live]')).toBe(region);
    fireEvent.click(screen.getByRole('button', { name: 'Done' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('hides the writes a viewer cannot make', async () => {
    server.use(meHandler('viewer', ['overview:read', 'users:read', 'groups:read', 'nodes:read']));
    renderApp(<UsersPage />, '/users');
    expect(await screen.findByText('alice')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Export' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Add user' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Import' })).toBeNull();
  });

  it('says so when a write from the user sheet fails', async () => {
    const error = vi.spyOn(toast, 'error');
    server.use(
      http.post('/api/users/bulk', () => HttpResponse.json({ error: 'boom' }, { status: 500 })),
      http.get('/api/users/:id/link', () => HttpResponse.json({ link: 'veil://alice' })),
      http.get('/api/users/:id/devices', () => HttpResponse.json([])),
      http.get('/api/usage', () =>
        HttpResponse.json({ scope: 'user', range: '7d', step: 3600, series: [], total_bytes: 0 }),
      ),
      http.get('/api/audit', () => HttpResponse.json({ items: [], next_cursor: null })),
    );
    renderApp(<UsersPage />, '/users?user=00000001');
    const sheet = await screen.findByRole('dialog');
    fireEvent.click(within(sheet).getByRole('button', { name: 'Disable' }));
    await waitFor(() =>
      expect(error).toHaveBeenCalledWith('1 user refused: Disabled', {
        description: 'alice: boom',
      }),
    );
    expect(error).toHaveBeenCalledTimes(1);
  });

  it('leaves a request refused whole to the one forbidden toast', async () => {
    const error = vi.spyOn(toast, 'error');
    server.use(
      http.post('/api/users/bulk', () =>
        HttpResponse.json({ error: 'forbidden' }, { status: 403 }),
      ),
    );
    renderApp(<UsersPage />, '/users');
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select alice' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select carol' }));
    const bar = screen.getByText('2 selected').parentElement!;
    fireEvent.click(within(bar).getByRole('button', { name: 'Disable' }));
    await waitFor(() => expect(error).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 50));
    expect(error).toHaveBeenCalledTimes(1);
    expect(error.mock.calls[0]?.[1]).toEqual({ id: 'forbidden' });
    expect(screen.getByText('2 selected')).toBeTruthy();
  });

  it('shows the device limit a user on the panel default really gets', async () => {
    server.use(
      http.get('/api/users', () =>
        HttpResponse.json([{ ...USERS[0], devices: 1, effective_device_limit: 3 }]),
      ),
      http.get('/api/users/:id/link', () => HttpResponse.json({ link: 'veil://alice' })),
      http.get('/api/users/:id/devices', () => HttpResponse.json([])),
      http.get('/api/usage', () =>
        HttpResponse.json({ scope: 'user', range: '7d', step: 3600, series: [], total_bytes: 0 }),
      ),
      http.get('/api/audit', () => HttpResponse.json({ items: [], next_cursor: null })),
    );
    renderApp(<UsersPage />, '/users?user=00000001');
    expect(await screen.findByText('1 of 3')).toBeTruthy();
    expect(within(await screen.findByRole('dialog')).getByText('Panel default (3)')).toBeTruthy();
  });

  it('keeps the user sheet open when the delete is refused', async () => {
    server.use(
      http.post('/api/users/bulk', () => HttpResponse.json({ error: 'boom' }, { status: 500 })),
      http.get('/api/users/:id/link', () => HttpResponse.json({ link: 'veil://alice' })),
      http.get('/api/users/:id/devices', () => HttpResponse.json([])),
      http.get('/api/usage', () =>
        HttpResponse.json({ scope: 'user', range: '7d', step: 3600, series: [], total_bytes: 0 }),
      ),
      http.get('/api/audit', () => HttpResponse.json({ items: [], next_cursor: null })),
    );
    renderApp(
      <>
        <UsersPage />
        <Toaster />
      </>,
      '/users?user=00000001',
    );
    const sheet = await screen.findByRole('dialog');
    fireEvent.click(within(sheet).getByRole('button', { name: 'Delete' }));
    fireEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Delete' }),
    );
    expect(await screen.findByText('1 user refused: Deleted')).toBeTruthy();
    expect(within(screen.getByRole('dialog')).getByText('alice')).toBeTruthy();
  });
});
