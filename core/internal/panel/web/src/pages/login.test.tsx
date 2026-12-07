import { QueryClient, QueryClientProvider } from '@tanstack/preact-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { LocationProvider } from 'preact-iso';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vite-plus/test';

import { useUi } from '../state/ui';
import { Login } from './login';

const server = setupServer();
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
  cleanup();
});
afterAll(() => server.close());
beforeEach(() => useUi.setState({ signedIn: false }));

function signIn(password: string) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <LocationProvider>
        <Login />
      </LocationProvider>
    </QueryClientProvider>,
  );
  fireEvent.input(screen.getByLabelText('Username'), { target: { value: 'admin' } });
  fireEvent.input(screen.getByLabelText('Password'), { target: { value: password } });
  fireEvent.submit(screen.getByRole('button', { name: 'Sign in' }));
}

describe('Login', () => {
  it('posts the credentials and signs in', async () => {
    let sent: unknown;
    server.use(
      http.post('/api/login', async ({ request }) => {
        sent = await request.json();
        return new HttpResponse(null, { status: 204 });
      }),
    );
    signIn('hunter2');
    await waitFor(() => expect(useUi.getState().signedIn).toBe(true));
    expect(sent).toEqual({ username: 'admin', password: 'hunter2' });
  });

  it('says so when the credentials are wrong', async () => {
    server.use(http.post('/api/login', () => new HttpResponse(null, { status: 401 })));
    signIn('nope');
    expect(await screen.findByRole('alert')).toHaveProperty(
      'textContent',
      'Wrong username or password',
    );
    expect(useUi.getState().signedIn).toBe(false);
  });
});
