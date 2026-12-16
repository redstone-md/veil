import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import { meHandler, mockApi, renderApp } from '@/test/render';

import type { NodeProfile } from '../control/types';
import { ProfilesPage } from './profiles-page';

const server = mockApi();

const EDGE: NodeProfile = {
  id: 'p1',
  name: 'edge',
  settings: { transports: [{ type: 'quic', listen: ':443' }] },
  revision: 2,
  created_at: 0,
  updated_at: 0,
  node_ids: ['n1'],
};

let created: unknown[];

beforeEach(() => {
  created = [];
  server.use(
    http.get('/api/node-profiles', () => HttpResponse.json([EDGE])),
    http.get('/api/nodes', () => HttpResponse.json([])),
    http.post('/api/node-profiles', async ({ request }) => {
      const body = await request.json();
      created.push(body);
      return HttpResponse.json({ ...EDGE, id: 'p2', name: 'new', node_ids: [] });
    }),
  );
});

describe('ProfilesPage', () => {
  it('lists profiles and keeps a used one from being deleted', async () => {
    renderApp(<ProfilesPage />, '/node-profiles');
    const row = (await screen.findByText('edge')).closest('tr')!;
    expect(within(row).getByText('quic :443')).toBeTruthy();
    expect(within(row).getByRole('button', { name: 'Delete' }).hasAttribute('disabled')).toBe(true);
  });

  it('sends the typed transports and deny list of a new profile', async () => {
    renderApp(<ProfilesPage />, '/node-profiles');
    fireEvent.click(await screen.findByRole('button', { name: 'New profile' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'ru' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add transport' }));
    fireEvent.change(within(dialog).getByLabelText('Target SNI'), {
      target: { value: 'www.microsoft.com' },
    });
    fireEvent.click(within(dialog).getByRole('switch', { name: 'Deny domains' }));
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Deny domains' }), {
      target: { value: 'preset:ru, example.com' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add profile' }));
    await waitFor(() => expect(created).toHaveLength(1));
    expect(created[0]).toEqual({
      name: 'ru',
      settings: {
        transports: [{ type: 'reality', listen: ':443', target_sni: 'www.microsoft.com' }],
        deny_domains: ['preset:ru', 'example.com'],
      },
    });
  });

  it('hides editing from an admin without nodes:manage', async () => {
    server.use(meHandler('viewer', ['nodes:read']));
    renderApp(<ProfilesPage />, '/node-profiles');
    expect(await screen.findByText('edge')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'New profile' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull();
  });
});
