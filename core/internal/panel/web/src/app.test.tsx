import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vite-plus/test';

import { App } from './app';
import { useUi } from './state/ui';

const server = setupServer();
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
  cleanup();
});
afterAll(() => server.close());
beforeEach(() => {
  // An expired session: the operator lands on /login signed out.
  useUi.setState({ signedIn: false });
  history.replaceState({}, '', '/login');
});

function submit(password: string) {
  fireEvent.input(screen.getByLabelText('Password'), { target: { value: password } });
  fireEvent.submit(screen.getByRole('button', { name: 'Sign in' }));
}

describe('sign-in at /login', () => {
  it('keeps the form after a wrong password, then lands on Users', async () => {
    server.use(
      http.post('/api/login', async ({ request }) => {
        const body = (await request.json()) as { password: string };
        return new HttpResponse(null, { status: body.password === 'right' ? 204 : 401 });
      }),
    );
    render(<App />);
    const username = screen.getByLabelText<HTMLInputElement>('Username');
    fireEvent.input(username, { target: { value: 'admin' } });

    submit('wrong');
    expect(await screen.findByRole('alert')).toHaveProperty(
      'textContent',
      'Wrong username or password',
    );
    expect(screen.getByLabelText<HTMLInputElement>('Username').value).toBe('admin');

    submit('right');
    expect(await screen.findByRole('heading', { name: 'Users' })).toBeTruthy();
    await waitFor(() => expect(location.pathname).toBe('/'));
  });
});
