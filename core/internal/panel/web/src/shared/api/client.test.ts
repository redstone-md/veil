import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vite-plus/test';

import { api, ApiError, isRefusal } from './client';

const server = setupServer();
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('api', () => {
  it('declares JSON on bodiless writes and returns undefined for 204', async () => {
    let contentType: string | null = null;
    server.use(
      http.delete('/api/users/u1', ({ request }) => {
        contentType = request.headers.get('Content-Type');
        return new HttpResponse(null, { status: 204 });
      }),
    );
    await expect(api('/api/users/u1', { method: 'DELETE' })).resolves.toBeUndefined();
    expect(contentType).toBe('application/json');
  });

  it('throws the status and the server message', async () => {
    server.use(
      http.post('/api/users', () =>
        HttpResponse.json({ error: 'name is required' }, { status: 400 }),
      ),
    );
    const err = await api('/api/users', { method: 'POST' }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 400, message: 'name is required' });
  });

  it("reads a refusal's code in the panel's words over its English sentence", async () => {
    server.use(
      http.post('/api/nodes/n1/commands', () =>
        HttpResponse.json(
          { code: 'command_unsupported', error: 'de-1 cannot restart: update it first' },
          { status: 409 },
        ),
      ),
    );
    const err = await api('/api/nodes/n1/commands', { method: 'POST' }).catch((e: unknown) => e);
    expect(err).toMatchObject({
      status: 409,
      message: 'This node runs an older release. Update it by hand first.',
    });
  });

  it('keeps the code a refusal names, but not free text', async () => {
    server.use(
      http.get('/api/users/u1/link', () =>
        HttpResponse.json({ error: 'no_private_key' }, { status: 409 }),
      ),
      http.post('/api/users', () =>
        HttpResponse.json({ error: 'name is required' }, { status: 400 }),
      ),
    );
    const coded = await api('/api/users/u1/link').catch((e: unknown) => e);
    const prose = await api('/api/users', { method: 'POST' }).catch((e: unknown) => e);
    expect(coded).toMatchObject({ status: 409, code: 'no_private_key' });
    expect(prose).toMatchObject({ status: 400, code: undefined });
  });

  it('tells a refusal (4xx) from a failure worth retrying', () => {
    expect(isRefusal(new ApiError(401, 'unauthorized'))).toBe(true);
    expect(isRefusal(new ApiError(409, 'no node can serve links yet'))).toBe(true);
    expect(isRefusal(new ApiError(502, 'Request failed (502)'))).toBe(false);
    expect(isRefusal(new TypeError('Failed to fetch'))).toBe(false);
  });
});
