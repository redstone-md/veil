import { QueryClient, QueryClientProvider } from '@tanstack/preact-query';
import { cleanup, render, screen, waitFor } from '@testing-library/preact';
import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vite-plus/test';

import { useUi } from '../state/ui';
import { useUsers } from './queries';
import type { User } from './types';

const alice: User = {
  id: 'u1',
  name: 'alice',
  created_at: 1_760_000_000,
  used_bytes: 0,
  status: 'active',
  usage_by_node: [],
  groups: [],
  device_limit: null,
  devices: 0,
};

const server = setupServer();
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
  cleanup();
});
afterAll(() => server.close());
beforeEach(() => useUi.setState({ signedIn: true }));

let renders = 0;
function UserNames() {
  renders++;
  const { data } = useUsers();
  return <p>{data ? data.map((u) => u.name).join(',') : 'loading'}</p>;
}

function mount() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <UserNames />
    </QueryClientProvider>,
  );
  return client;
}

describe('useUsers', () => {
  it('re-renders only when the data really changes', async () => {
    renders = 0;
    let body: User[] = [alice];
    server.use(http.get('/api/users', () => HttpResponse.json(body)));
    const client = mount();
    await screen.findByText('alice');
    const settled = renders;

    await client.refetchQueries({ queryKey: ['users'] }); // identical JSON
    expect(renders).toBe(settled);

    body = [alice, { ...alice, id: 'u2', name: 'bob' }];
    await client.refetchQueries({ queryKey: ['users'] });
    await screen.findByText('alice,bob');
    expect(renders).toBe(settled + 1);
  });

  it('signs the operator out on a 401', async () => {
    server.use(http.get('/api/users', () => new HttpResponse(null, { status: 401 })));
    mount();
    await waitFor(() => expect(useUi.getState().signedIn).toBe(false));
  });
});
