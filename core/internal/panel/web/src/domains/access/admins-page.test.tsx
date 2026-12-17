import { fireEvent, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

import type { Admin } from '@/shared/api/types';
import { mockApi, renderApp } from '@/test/render';

import { AdminsPage } from './admins-page';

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
});
