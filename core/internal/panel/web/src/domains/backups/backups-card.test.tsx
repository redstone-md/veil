import { fireEvent, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

import { SettingsPage } from '@/domains/groups/settings-page';
import { meHandler, mockApi, renderApp } from '@/test/render';

import { BackupsCard } from './components/backups-card';
import type { Backups, BackupSettings } from './types';

const server = mockApi();

const BACKUPS: Backups = {
  available: true,
  dir: '/var/lib/veil/backups',
  settings: { enabled: true, interval_hours: 24, keep: 7 },
  snapshots: [
    { name: 'veil-panel-20261216T000000Z.tar.gz', size: 2_400_000, created_at: 1_797_379_200 },
  ],
};

describe('BackupsCard', () => {
  it('lists snapshots, backs up now and saves the schedule', async () => {
    let posted = false;
    let saved: BackupSettings | undefined;
    server.use(
      http.get('/api/backups', () => HttpResponse.json(BACKUPS)),
      http.post('/api/backups', () => {
        posted = true;
        return HttpResponse.json(BACKUPS.snapshots[0], { status: 201 });
      }),
      http.put('/api/backups/settings', async ({ request }) => {
        saved = (await request.json()) as BackupSettings;
        return HttpResponse.json(saved);
      }),
    );
    renderApp(<BackupsCard />, '/settings');

    expect(await screen.findByText('veil-panel-20261216T000000Z.tar.gz')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Download' }).getAttribute('href')).toBe(
      '/api/backups/veil-panel-20261216T000000Z.tar.gz',
    );
    fireEvent.click(screen.getByRole('button', { name: 'Back up now' }));
    await waitFor(() => expect(posted).toBe(true));

    fireEvent.change(screen.getByLabelText('Snapshots to keep'), { target: { value: '14' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(saved).toEqual({ enabled: true, interval_hours: 24, keep: 14 }));
  });

  it('is hidden from admins who cannot manage backups', async () => {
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
});
