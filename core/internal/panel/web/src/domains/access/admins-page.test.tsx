import { fireEvent, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

import type { Admin } from '@/shared/api/types';
import { meHandler, mockApi, renderApp } from '@/test/render';

import { AdminsPage } from './admins-page';
import { AccessDialog } from './components/access-dialog';

const server = mockApi();

const ROOT: Admin = {
  username: 'root',
  role: 'owner',
  workspaces: [],
  disabled: false,
  created_at: 0,
  totp: false,
  passkeys: 0,
};

describe('AdminsPage', () => {
  it('shows a generated one-time password once after adding an admin', async () => {
    let body: unknown;
    server.use(
      http.get('/api/admins', () => HttpResponse.json([ROOT])),
      http.post('/api/admins', async ({ request }) => {
        body = await request.json();
        return HttpResponse.json(
          { admin: { ...ROOT, username: 'noc', role: 'operator' }, password: 'once-only-secret' },
          { status: 201 },
        );
      }),
    );
    renderApp(<AdminsPage />, '/admins');
    expect(await screen.findByText('You')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Add admin' }));
    fireEvent.change(screen.getByLabelText('Username'), { target: { value: 'noc' } });
    fireEvent.submit(screen.getByLabelText('Username').closest('form')!);
    expect(await screen.findByText('once-only-secret')).toBeTruthy();
    expect(body).toEqual({ username: 'noc', role: 'operator' });
  });

  it('adds a workspace row without saving the access', async () => {
    let patched = false;
    server.use(
      meHandler('owner', undefined, [
        { id: 'default', name: 'Default' },
        { id: 'acme', name: 'Acme' },
      ]),
      http.patch('/api/admins/:name', () => {
        patched = true;
        return HttpResponse.json(ROOT);
      }),
    );
    const noc: Admin = {
      ...ROOT,
      username: 'noc',
      role: '',
      workspaces: [{ workspace: 'default', role: 'operator' }],
    };
    renderApp(<AccessDialog admin={noc} open onOpenChange={() => {}} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Add workspace' }));
    expect(await screen.findAllByRole('button', { name: 'Remove workspace role' })).toHaveLength(2);
    expect(patched).toBe(false);
  });
});
