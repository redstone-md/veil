import { fireEvent, screen, within } from '@testing-library/react';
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
      http.get('/api/me/2fa', () => HttpResponse.json(OFF)),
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
  });
});
