import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

import type { MySignIn } from '@/shared/api/types';
import { mockApi, renderApp } from '@/test/render';

import { AccountPage } from './account-page';

const server = mockApi();

const OFF: MySignIn = {
  totp: false,
  recovery_codes_left: 0,
  passkeys: [],
  identities: [],
  required: false,
  passkeys_available: false,
};

describe('AccountPage', () => {
  it('turns on an authenticator app and shows the recovery codes once', async () => {
    let confirmed: unknown;
    server.use(
      // Like the server: once confirmed, the app is on.
      http.get('/api/me/2fa', () =>
        HttpResponse.json(confirmed ? { ...OFF, totp: true, recovery_codes_left: 2 } : OFF),
      ),
      http.post('/api/me/2fa/totp', () =>
        HttpResponse.json({ secret: 'JBSWY3DPEHPK3PXP', uri: 'otpauth://totp/x', qr_png: 'AA==' }),
      ),
      http.post('/api/me/2fa/totp/confirm', async ({ request }) => {
        confirmed = await request.json();
        return HttpResponse.json({
          recovery_codes: ['aaaa-bbbb-cccc-dddd', 'eeee-ffff-gggg-hhhh'],
        });
      }),
    );
    renderApp(<AccountPage />, '/account');
    fireEvent.click(await screen.findByRole('button', { name: 'Set up' }));
    const dialog = await screen.findByRole('dialog');
    expect(await within(dialog).findByText('JBSWY3DPEHPK3PXP')).toBeTruthy();

    fireEvent.change(within(dialog).getByLabelText('Code from the app'), {
      target: { value: '123456' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Turn on' }));
    expect(await within(dialog).findByText('aaaa-bbbb-cccc-dddd')).toBeTruthy();
    expect(confirmed).toEqual({ code: '123456' });
    // The page learns the app is on; the codes stay until Done.
    expect(await screen.findByText('On · 2 of 10 recovery codes left')).toBeTruthy();
    expect(screen.getByText('aaaa-bbbb-cccc-dddd')).toBeTruthy();
  });

  it('starts a fresh authenticator secret each time setup opens', async () => {
    let started = 0;
    server.use(
      http.get('/api/me/2fa', () => HttpResponse.json(OFF)),
      http.post('/api/me/2fa/totp', () => {
        started++;
        return HttpResponse.json({
          secret: `SECRET${started}`,
          uri: 'otpauth://totp/x',
          qr_png: 'AA==',
        });
      }),
    );
    renderApp(<AccountPage />, '/account');
    fireEvent.click(await screen.findByRole('button', { name: 'Set up' }));
    expect(await within(await screen.findByRole('dialog')).findByText('SECRET1')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());

    fireEvent.click(screen.getByRole('button', { name: 'Set up' }));
    expect(await within(await screen.findByRole('dialog')).findByText('SECRET2')).toBeTruthy();
    expect(started).toBe(2);
  });
});
