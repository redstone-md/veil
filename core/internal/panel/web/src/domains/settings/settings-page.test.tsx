import { fireEvent, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

import type { Defaults } from '@/shared/api/types';
import { meHandler, mockApi, renderApp } from '@/test/render';

import { SettingsPage } from './settings-page';

const server = mockApi();

describe('SettingsPage', () => {
  it('hides backups from admins who cannot manage them', async () => {
    server.use(
      meHandler('admin', ['settings:read', 'settings:write']),
      http.get('/api/defaults', () =>
        HttpResponse.json({ group_id: 'g1', device_limit: 0, reset_strategy: 'month' }),
      ),
      http.get('/api/groups', () => HttpResponse.json([])),
    );
    renderApp(<SettingsPage />, '/settings');

    expect(await screen.findByText('New users')).toBeTruthy();
    expect(screen.queryByText('Backups')).toBeNull();
  });

  it('does not save a device limit it cannot read', async () => {
    const saved: Defaults[] = [];
    server.use(
      http.get('/api/defaults', () =>
        HttpResponse.json({ group_id: 'g1', device_limit: 3, reset_strategy: 'month' }),
      ),
      http.get('/api/groups', () => HttpResponse.json([])),
      http.get('/api/backups', () =>
        HttpResponse.json({ available: false, settings: {}, snapshots: [] }),
      ),
      http.put('/api/defaults', async ({ request }) => {
        const body = (await request.json()) as Defaults;
        saved.push(body);
        return HttpResponse.json(body);
      }),
    );
    renderApp(<SettingsPage />, '/settings');

    const limit = await screen.findByLabelText('Devices per user');
    fireEvent.change(limit, { target: { value: 'many' } });
    fireEvent.submit(limit.closest('form')!);
    fireEvent.change(limit, { target: { value: '5' } });
    fireEvent.submit(limit.closest('form')!);
    await waitFor(() => expect(saved).toHaveLength(1));
    expect(saved[0]).toMatchObject({ device_limit: 5 });
  });
});
