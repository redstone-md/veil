import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { useLocation } from 'react-router';
import { toast } from 'sonner';
import { beforeEach, describe, expect, it } from 'vite-plus/test';

import type { Me, WorkspaceNode } from '@/shared/api/types';
import { useUi } from '@/shared/state/ui';
import { meHandler, mockApi, renderApp } from '@/test/render';
// The router moves once the overview's code has loaded; have it loaded before any test.
import '@/domains/overview/overview-page';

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

/** Where the router is, so a test can see a redirect. */
function Where() {
  return <p>at {useLocation().pathname}</p>;
}

describe('the routes', () => {
  const acmeAdmin: Me = {
    username: 'ann',
    role: '',
    permissions: ['users:read', 'nodes:read', 'owners:manage'],
    workspaces: [{ id: 'ws-acme', name: 'Acme', role: 'admin' }],
    workspace_admin: true,
  };
  const node = (id: string): WorkspaceNode => ({
    id,
    name: id,
    state: 'online',
    created_at: 0,
    group_ids: ['g1'],
    country: '',
    region: '',
  });

  it.each(['/node-profiles', '/sign-in'])(
    'send a workspace admin from %s, which the navigation hides from them, home',
    async (path) => {
      server.use(
        http.get('/api/me', () => HttpResponse.json(acmeAdmin)),
        http.get('/api/nodes', () => HttpResponse.json([node('n1'), node('n2')])),
        // The rest of the console is beside the point here.
        http.get('/api/*', () => HttpResponse.json({ error: 'not_found' }, { status: 404 })),
      );
      renderApp(
        <>
          <SignedIn />
          <Where />
        </>,
        path,
      );
      expect(await screen.findByText('at /')).toBeTruthy();
    },
  );

  it('send a fresh sign-in from the login page home', async () => {
    server.use(
      meHandler(),
      http.get('/api/*', () => HttpResponse.json({ error: 'not_found' }, { status: 404 })),
    );
    renderApp(
      <>
        <SignedIn />
        <Where />
      </>,
      '/login',
    );
    expect(await screen.findByText('at /')).toBeTruthy();
  });

  it('say so at an address that is no page, with a way home', async () => {
    server.use(
      meHandler(),
      http.get('/api/*', () => HttpResponse.json({ error: 'not_found' }, { status: 404 })),
    );
    renderApp(
      <>
        <SignedIn />
        <Where />
      </>,
      '/nowhere',
    );
    expect(await screen.findByText('Page not found')).toBeTruthy();
    expect(screen.getByText('The console has no page at /nowhere.')).toBeTruthy();
    expect(screen.getByText('at /nowhere')).toBeTruthy();
    fireEvent.click(screen.getByRole('link', { name: 'Go to the dashboard' }));
    expect(await screen.findByText('at /')).toBeTruthy();
  });
});
