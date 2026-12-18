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

  it('tells a refusal (4xx) from a failure worth retrying', () => {
    expect(isRefusal(new ApiError(401, 'unauthorized'))).toBe(true);
    expect(isRefusal(new ApiError(409, 'no node can serve links yet'))).toBe(true);
    expect(isRefusal(new ApiError(502, 'Request failed (502)'))).toBe(false);
    expect(isRefusal(new TypeError('Failed to fetch'))).toBe(false);
  });
});
