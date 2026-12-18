import { fireEvent, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

import { meHandler, mockApi, renderApp } from '@/test/render';

import { UserLink } from './user-link';

const server = mockApi();

const NO_KEY = () => HttpResponse.json({ error: 'no_private_key' }, { status: 409 });

describe('UserLink', () => {
  it('offers to reset the key of a user the panel holds no key for', async () => {
    let reset = false;
    server.use(
      http.get('/api/users/u1/link', () =>
        reset ? HttpResponse.json({ link: 'veil://u1-new' }) : NO_KEY(),
      ),
      http.post('/api/users/u1/reset-key', () => {
        reset = true;
        return HttpResponse.json({ id: 'u1' });
      }),
    );
    renderApp(<UserLink id="u1" />);

    expect(await screen.findByText(/has no stored key yet/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Reset key' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Reset key' }));

    await waitFor(() => expect(screen.getByText('veil://u1-new')).toBeTruthy());
  });

  it('only explains the missing key to an admin who cannot reset it', async () => {
    server.use(
      meHandler('viewer', ['users:read', 'users:links']),
      http.get('/api/users/u1/link', NO_KEY),
    );
    renderApp(<UserLink id="u1" />);

    expect(await screen.findByText(/has no stored key yet/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Reset key' })).toBeNull();
  });

  it('says why a user whose groups have no nodes has no link', async () => {
    server.use(
      http.get('/api/users/u1/link', () =>
        HttpResponse.json({ error: 'no_nodes' }, { status: 409 }),
      ),
    );
    renderApp(<UserLink id="u1" />);

    expect(await screen.findByText("No link yet: this user's groups have no nodes.")).toBeTruthy();
  });
});
