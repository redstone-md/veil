import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { toast } from 'sonner';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import { useUi } from '@/shared/state/ui';
import { mockApi, renderApp } from '@/test/render';

import { App, SignedIn } from './app';

const server = mockApi();

beforeEach(() => {
  useUi.setState({ signedIn: false });
  server.use(
    http.get('/api/auth/methods', () =>
      HttpResponse.json({ password: true, passkey: false, oidc: null }),
    ),
  );
});

describe('App', () => {
  it('shows toasts on the login page, outside the console frame', async () => {
    render(<App />);
    expect(await screen.findByRole('button', { name: 'Sign in' })).toBeTruthy();
    act(() => void toast.error('Session ended'));
    expect(await screen.findByText('Session ended')).toBeTruthy();
  });
});

describe('SignedIn', () => {
  it('offers to try again when the console cannot learn who is signed in', async () => {
    let asked = 0;
    server.use(
      http.get('/api/me', () => {
        asked++;
        return HttpResponse.json({ error: 'internal error' }, { status: 500 });
      }),
    );
    renderApp(<SignedIn />);
    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(asked).toBe(2));
  });
});
