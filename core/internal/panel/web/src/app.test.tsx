import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/preact';
import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vite-plus/test';

import type { Overview } from './api/types';
import { App } from './app';
import { useUi } from './state/ui';

const EMPTY_OVERVIEW: Overview = {
  users_total: 0,
  users_active: 0,
  users_with_quota: 0,
  users_at_quota: 0,
  bytes_used_month: 0,
  nodes_total: 0,
  nodes_online: 0,
  rate_bps: 0,
  rate_series: [],
};

// The signed-in pages poll these.
const data = [
  http.get('/api/overview', () => HttpResponse.json(EMPTY_OVERVIEW)),
  http.get('/api/users', () => HttpResponse.json([])),
  http.get('/api/nodes', () => HttpResponse.json([])),
  http.get('/api/groups', () => HttpResponse.json([])),
  http.get('/api/defaults', () => HttpResponse.json({ group_id: 'g-default', device_limit: 0 })),
  http.get('/api/version', () =>
    HttpResponse.json({ version: 'v0.4.1', commit: '4c1e9a2', date: '2026-12-04T09:30:00Z' }),
  ),
];

const server = setupServer(...data);
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
  cleanup();
});
afterAll(() => server.close());

function submit(password: string) {
  fireEvent.input(screen.getByLabelText('Password'), { target: { value: password } });
  fireEvent.submit(screen.getByRole('button', { name: 'Sign in' }));
}

describe('sign-in at /login', () => {
  beforeEach(() => {
    // An expired session: the operator lands on /login signed out.
    useUi.setState({ signedIn: false });
    history.replaceState({}, '', '/login');
  });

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
    expect(await screen.findByRole('heading', { name: /^Users/ })).toBeTruthy();
    await waitFor(() => expect(location.pathname).toBe('/'));
  });
});

describe('top bar', () => {
  beforeEach(() => {
    useUi.setState({ signedIn: true });
    history.replaceState({}, '', '/');
  });

  it('switches between Users, Nodes and Groups', async () => {
    render(<App />);
    const sections = within(screen.getByRole('navigation', { name: 'Sections' }));
    expect(sections.getByRole('link', { name: 'Users' }).getAttribute('aria-current')).toBe('page');

    fireEvent.click(sections.getByRole('link', { name: 'Nodes' }));
    expect(await screen.findByRole('heading', { name: 'Nodes' })).toBeTruthy();
    expect(location.pathname).toBe('/nodes');
    expect(sections.getByRole('link', { name: 'Nodes' }).getAttribute('aria-current')).toBe('page');
    expect(sections.getByRole('link', { name: 'Users' }).getAttribute('aria-current')).toBeNull();

    fireEvent.click(sections.getByRole('link', { name: 'Groups' }));
    expect(await screen.findByRole('heading', { name: 'Groups' })).toBeTruthy();
    expect(location.pathname).toBe('/groups');
    expect(sections.getByRole('link', { name: 'Groups' }).getAttribute('aria-current')).toBe(
      'page',
    );
  });

  it('signs out', async () => {
    server.use(http.post('/api/logout', () => new HttpResponse(null, { status: 204 })));
    render(<App />);
    fireEvent.click(screen.getByRole('button', { name: 'Sign out' }));
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeTruthy();
    expect(useUi.getState().signedIn).toBe(false);
  });
});
