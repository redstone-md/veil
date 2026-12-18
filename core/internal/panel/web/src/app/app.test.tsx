import { act, render, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { toast } from 'sonner';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import { useUi } from '@/shared/state/ui';
import { mockApi } from '@/test/render';

import { App } from './app';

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
