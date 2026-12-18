import { screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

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
});
