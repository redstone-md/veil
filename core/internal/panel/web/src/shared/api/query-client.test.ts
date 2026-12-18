import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { toast } from 'sonner';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vite-plus/test';

import { api } from './client';
import { useUi } from '@/shared/state/ui';

import { KEYS } from './keys';
import { createQueryClient, queryClient } from './query-client';

const server = setupServer();
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
  vi.restoreAllMocks();
});
afterAll(() => server.close());

/** Runs one write through a fresh client's mutation cache, as useMutation would. */
async function write(mutationFn: () => Promise<unknown>, meta?: { inline?: boolean }) {
  const client = createQueryClient();
  const mutation = client.getMutationCache().build(client, { mutationFn, meta });
  await mutation.execute(undefined).catch(() => undefined);
}

describe('failed writes', () => {
  it('are toasted once, wherever they were started', async () => {
    const error = vi.spyOn(toast, 'error');
    server.use(
      http.delete('/api/users/u1', () => HttpResponse.json({ error: 'boom' }, { status: 500 })),
    );
    await write(() => api('/api/users/u1', { method: 'DELETE' }));
    expect(error).toHaveBeenCalledTimes(1);
    expect(error).toHaveBeenCalledWith('boom');
  });

  it('are not toasted again after the client said the role forbids them', async () => {
    const error = vi.spyOn(toast, 'error');
    server.use(
      http.delete('/api/users/u1', () =>
        HttpResponse.json({ error: 'forbidden' }, { status: 403 }),
      ),
    );
    await write(() => api('/api/users/u1', { method: 'DELETE' }));
    expect(error).toHaveBeenCalledTimes(1);
  });

  it('stay quiet when the screen shows the error next to its form', async () => {
    const error = vi.spyOn(toast, 'error');
    await write(() => Promise.reject(new Error('name is required')), { inline: true });
    expect(error).not.toHaveBeenCalled();
  });
});

describe('an expired session', () => {
  it("drops what the previous admin's console had cached", async () => {
    useUi.setState({ signedIn: true });
    queryClient.setQueryData(KEYS.me, { username: 'previous' });
    server.use(http.get('/api/users', () => new HttpResponse(null, { status: 401 })));
    await api('/api/users').catch(() => undefined);
    expect(useUi.getState().signedIn).toBe(false);
    expect(queryClient.getQueryData(KEYS.me)).toBeUndefined();
  });
});
