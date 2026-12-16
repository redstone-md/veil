import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import type { User } from '@/shared/api/types';
import { mockApi, renderApp } from '@/test/render';

import { UsersPage } from './users-page';

const server = mockApi();

const user = (id: string, name: string, status: User['status']): User => ({
  id,
  name,
  created_at: 0,
  used_bytes: 0,
  status,
  usage_by_node: [],
  groups: ['g1'],
  device_limit: null,
  devices: 0,
});

const USERS = [
  user('00000001', 'alice', 'active'),
  user('00000002', 'bob', 'quota_exceeded'),
  user('00000003', 'carol', 'active'),
];

let patches: { id: string; body: unknown }[];

beforeEach(() => {
  patches = [];
  server.use(
    http.get('/api/users', () => HttpResponse.json(USERS)),
    http.get('/api/groups', () =>
      HttpResponse.json([{ id: 'g1', name: 'Home', nodes: 1, users: 3 }]),
    ),
    http.get('/api/nodes', () => HttpResponse.json([])),
    http.patch('/api/users/:id', async ({ params, request }) => {
      patches.push({ id: String(params.id), body: await request.json() });
      return HttpResponse.json(USERS.find((u) => u.id === params.id));
    }),
  );
});

describe('UsersPage', () => {
  it('shows only the users of the status in the URL', async () => {
    renderApp(<UsersPage />, '/users?status=quota_exceeded');
    expect(await screen.findByText('bob')).toBeTruthy();
    expect(screen.queryByText('alice')).toBeNull();
    expect(screen.queryByText('carol')).toBeNull();
  });

  it('disables every selected user in one action', async () => {
    renderApp(<UsersPage />, '/users');
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Select alice' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select carol' }));
    const bar = screen.getByText('2 selected').parentElement!;
    fireEvent.click(within(bar).getByRole('button', { name: 'Disable' }));
    await waitFor(() => expect(patches).toHaveLength(2));
    expect(patches).toEqual([
      { id: '00000001', body: { status: 'revoked' } },
      { id: '00000003', body: { status: 'revoked' } },
    ]);
  });
});
