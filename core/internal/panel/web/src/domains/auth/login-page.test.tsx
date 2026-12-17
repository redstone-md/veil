import { fireEvent, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import { useUi } from '@/shared/state/ui';
import { mockApi, renderApp } from '@/test/render';

import { LoginPage } from './login-page';

const server = mockApi();
beforeEach(() => {
  useUi.setState({ signedIn: false });
  server.use(
    http.get('/api/auth/methods', () =>
      HttpResponse.json({ password: true, passkey: false, oidc: { name: 'Keycloak' } }),
    ),
  );
});

function signIn(password: string) {
  renderApp(<LoginPage />, '/login');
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

  it('asks for the code after the password and signs in only once it is right', async () => {
    const codes: unknown[] = [];
    server.use(
      http.post('/api/login', () => HttpResponse.json({ next: '2fa', totp: true, passkey: false })),
      http.post('/api/auth/2fa', async ({ request }) => {
        const body = (await request.json()) as { code: string };
        codes.push(body.code);
        return body.code === '123456'
          ? new HttpResponse(null, { status: 204 })
          : HttpResponse.json({ error: 'wrong_code' }, { status: 401 });
      }),
    );
    signIn('hunter2');
    const code = await screen.findByLabelText('Code');
    expect(useUi.getState().signedIn).toBe(false);

    fireEvent.change(code, { target: { value: '000000' } });
    fireEvent.submit(screen.getByRole('button', { name: 'Continue' }));
    expect((await screen.findByRole('alert')).textContent).toBe(
      'That code is wrong or was already used.',
    );

    fireEvent.change(code, { target: { value: '123456' } });
    fireEvent.submit(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(useUi.getState().signedIn).toBe(true));
    expect(codes).toEqual(['000000', '123456']);
  });

  it('offers the OIDC provider and explains a failed return', async () => {
    renderApp(<LoginPage />, '/login?error=oidc_domain');
    expect(await screen.findByRole('button', { name: 'Sign in with Keycloak' })).toBeTruthy();
    expect(screen.getByRole('alert').textContent).toBe(
      'Your email address is not verified or not in an allowed domain.',
    );
  });
});
