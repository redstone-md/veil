import { screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import type { ReactNode } from 'react';

import { useMe } from '@/domains/access/api';
import { GroupsPage } from '@/domains/groups/groups-page';
import type { Group, MeWorkspace } from '@/shared/api/types';
import { useWorkspaceFilter } from '@/shared/state/workspace';
import { meHandler, mockApi, renderApp } from '@/test/render';

import { WorkspaceSwitcher } from './components/workspace-switcher';

const server = mockApi();

const TWO: MeWorkspace[] = [
  { id: 'default', name: 'Default' },
  { id: 'ws-acme', name: 'Acme' },
];
const GROUPS: Group[] = [
  { id: 'g1', name: 'Home', workspace: 'default', nodes: 1, users: 2 },
  { id: 'g2', name: 'Resold', workspace: 'ws-acme', nodes: 1, users: 5 },
];

let groupQueries: string[];

beforeEach(() => {
  groupQueries = [];
  useWorkspaceFilter.setState({ workspace: '' });
  server.use(
    http.get('/api/groups', ({ request }) => {
      groupQueries.push(new URL(request.url).search);
      return HttpResponse.json(GROUPS);
    }),
    http.get('/api/defaults', () =>
      HttpResponse.json({ group_id: 'g1', device_limit: 0, reset_strategy: 'month' }),
    ),
  );
});

function Console() {
  return (
    <>
      <WorkspaceSwitcher />
      <GroupsPage />
    </>
  );
}

describe('workspace chrome', () => {
  it('stays out of a console with a single workspace', async () => {
    renderApp(<Console />);
    expect(await screen.findByText('Resold')).toBeTruthy();
    expect(screen.queryByRole('combobox', { name: 'Workspace' })).toBeNull();
    expect(screen.queryByRole('columnheader', { name: 'Workspace' })).toBeNull();
  });

  it('shows the switcher and a Workspace column once there are several', async () => {
    server.use(meHandler(undefined, undefined, TWO));
    renderApp(<Console />);
    expect(await screen.findByRole('combobox', { name: 'Workspace' })).toBeTruthy();
    expect(screen.getByRole('columnheader', { name: 'Workspace' })).toBeTruthy();
    expect(screen.getByRole('cell', { name: 'Acme' })).toBeTruthy();
  });

  it('narrows the lists to the chosen workspace', async () => {
    server.use(meHandler(undefined, undefined, TWO));
    useWorkspaceFilter.setState({ workspace: 'ws-acme' });
    renderApp(<Console />);
    expect(await screen.findByRole('combobox', { name: 'Workspace' })).toBeTruthy();
    await waitFor(() => expect(groupQueries).toContain('?workspace=ws-acme'));
    expect(screen.queryByRole('columnheader', { name: 'Workspace' })).toBeNull();
  });

  it('drops a stored workspace the admin no longer sees, with no switcher on screen', async () => {
    server.use(meHandler(undefined, undefined, TWO));
    useWorkspaceFilter.setState({ workspace: 'ws-deleted' });
    // As the console does: nothing under the shell asks before /api/me answers.
    renderApp(
      <AfterMe>
        <GroupsPage />
      </AfterMe>,
    );
    expect(await screen.findByText('Resold')).toBeTruthy();
    expect(groupQueries).toEqual(['']);
    expect(useWorkspaceFilter.getState().workspace).toBe('');
  });
});

function AfterMe({ children }: { children: ReactNode }) {
  return useMe().data ? children : null;
}
