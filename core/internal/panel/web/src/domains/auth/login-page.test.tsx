import { fireEvent, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import { useUi } from '@/shared/state/ui';
import { mockApi, renderApp } from '@/test/render';

import { LoginPage } from './login-page';

const server = mockApi();
beforeEach(() => useUi.setState({ signedIn: false }));

function signIn(password: string) {
  renderApp(<LoginPage />);
  fireEvent.change(screen.getByLabelText('Username'), { target: { value: 'admin' } });
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: password } });
  fireEvent.submit(screen.getByRole('button', { name: 'Sign in' }));
}

describe('LoginPage', () => {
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
    expect((await screen.findByRole('alert')).textContent).toBe('Wrong username or password');
    expect(useUi.getState().signedIn).toBe(false);
  });
});
