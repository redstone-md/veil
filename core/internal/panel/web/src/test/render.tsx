import { QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';
import { afterAll, afterEach, beforeAll } from 'vite-plus/test';

import { createQueryClient } from '@/shared/api/query-client';
import type { Me, MeWorkspace, Permission, Role } from '@/shared/api/types';
import { TooltipProvider } from '@/shared/ui/tooltip';

const ALL: Permission[] = [
  'overview:read',
  'users:read',
  'users:links',
  'users:billing',
  'users:write',
  'users:delete',
  'groups:read',
  'groups:write',
  'nodes:read',
  'nodes:write',
  'nodes:manage',
  'settings:read',
  'settings:write',
  'admins:manage',
  'owners:manage',
  'tokens:manage',
  'audit:read',
  'metrics:read',
  'notifications:manage',
  'workspaces:manage',
  'backups:manage',
];

/** A small install: everything in the built-in workspace. */
const ONE_WORKSPACE: MeWorkspace[] = [{ id: 'default', name: 'Default' }];

/**
 * GET /api/me answering an admin with role and permissions (an owner's by
 * default) who sees the given workspaces (only Default by default).
 */
export function meHandler(
  role: Role = 'owner',
  permissions: Permission[] = ALL,
  workspaces: MeWorkspace[] = ONE_WORKSPACE,
) {
  const me: Me = { username: 'root', role, permissions, workspaces, workspace_admin: false };
  return http.get('/api/me', () => HttpResponse.json(me));
}

/**
 * An msw server for one test file; unhandled requests fail the test. The
 * caller is an owner unless a test installs another meHandler.
 */
export function mockApi() {
  const server = setupServer(meHandler());
  beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
  afterEach(() => server.resetHandlers());
  afterAll(() => server.close());
  return server;
}

/** Renders with the app's providers, a fresh query cache (without retries) and a router at `route`. */
export function renderApp(ui: ReactNode, route = '/') {
  const client = createQueryClient();
  client.setDefaultOptions({ queries: { retry: false } });
  return render(
    <QueryClientProvider client={client}>
      <TooltipProvider>
        <MemoryRouter initialEntries={[route]}>{ui}</MemoryRouter>
      </TooltipProvider>
    </QueryClientProvider>,
  );
}
