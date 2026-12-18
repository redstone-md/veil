import { screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import type { Group, Me, WorkspaceNode } from '@/shared/api/types';
import { mockApi, renderApp } from '@/test/render';

import { NodesPage } from './nodes-page';

const server = mockApi();

/** An operator of Acme only. */
const acmeAdmin: Me = {
  username: 'ann',
  role: '',
  permissions: ['overview:read', 'users:read', 'groups:read', 'nodes:read'],
  workspaces: [{ id: 'ws-acme', name: 'Acme', role: 'operator' }],
  workspace_admin: true,
};

/** Nodes as the API shows them to a workspace admin: no address, load, setup or cap. */
const nodes: WorkspaceNode[] = [
  {
    id: 'n1',
    name: 'ams-01',
    state: 'online',
    created_at: 0,
    last_poll: 100,
    group_ids: ['g1'],
    country: 'NL',
    region: 'Amsterdam',
  },
  {
    id: 'n2',
    name: 'fra-01',
    state: 'offline',
    created_at: 0,
    group_ids: ['g1'],
    country: '',
    region: '',
  },
];

const groups: Group[] = [{ id: 'g1', name: 'acme', workspace: 'ws-acme', nodes: 2, users: 1 }];

beforeEach(() => {
  server.use(
    http.get('/api/me', () => HttpResponse.json(acmeAdmin)),
    http.get('/api/nodes', () => HttpResponse.json(nodes)),
    http.get('/api/groups', () => HttpResponse.json(groups)),
    http.get('/api/version', () => HttpResponse.json({ version: 'v1', commit: '', date: '' })),
  );
});

describe('NodesPage for a workspace admin', () => {
  it('lists the nodes and opens one with what the admin may see', async () => {
    renderApp(<NodesPage />, '/nodes?node=n1');
    expect(await screen.findByRole('heading', { name: /ams-01/ })).toBeTruthy();
    expect(screen.getByRole('button', { name: /fra-01/ })).toBeTruthy();
    expect(screen.getByText(/Amsterdam/)).toBeTruthy();
    expect(screen.queryByText('Throughput now')).toBeNull();
  });
});
