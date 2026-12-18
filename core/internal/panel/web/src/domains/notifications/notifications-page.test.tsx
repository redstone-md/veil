import { fireEvent, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

import { mockApi, renderApp } from '@/test/render';

import { NotificationsPage } from './notifications-page';
import type { Channel, ChannelBody, EventType } from './types';

const server = mockApi();

const EVENTS: EventType[] = [
  { type: 'user.created', domain: 'user' },
  { type: 'user.expiring', domain: 'user' },
  { type: 'node.offline', domain: 'node' },
];

describe('NotificationsPage', () => {
  it('shows a workspace admin the warning thresholds without a way to change them', async () => {
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({
          username: 'ws',
          role: 'admin',
          permissions: ['notifications:manage'],
          workspaces: [{ id: 'acme', name: 'Acme' }],
          workspace_admin: true,
        }),
      ),
      http.get('/api/notifications/channels', () => HttpResponse.json([])),
      http.get('/api/notifications/settings', () =>
        HttpResponse.json({
          expiry_warning_days: 3,
          quota_warning_percent: 80,
          node_offline_minutes: 5,
        }),
      ),
    );
    renderApp(<NotificationsPage />, '/notifications');

    const days = await screen.findByLabelText(/days/i);
    expect((days as HTMLInputElement).disabled).toBe(true);
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
  });

  it('adds a webhook for chosen events and shows its secret once', async () => {
    let sent: ChannelBody | undefined;
    server.use(
      http.get('/api/notifications/channels', () => HttpResponse.json([])),
      http.get('/api/notifications/events', () => HttpResponse.json(EVENTS)),
      http.get('/api/notifications/settings', () =>
        HttpResponse.json({
          expiry_warning_days: 3,
          quota_warning_percent: 80,
          node_offline_minutes: 5,
        }),
      ),
      http.post('/api/notifications/channels', async ({ request }) => {
        sent = (await request.json()) as ChannelBody;
        const created: Channel = {
          id: 'c1',
          kind: 'webhook',
          name: sent.name ?? '',
          url: sent.url,
          allow_private: false,
          events: sent.events ?? [],
          enabled: true,
          created_at: 1_797_000_000,
          secret: 'whsec_test-secret',
        };
        return HttpResponse.json(created, { status: 201 });
      }),
    );
    renderApp(<NotificationsPage />, '/notifications');

    fireEvent.click(await screen.findByRole('button', { name: 'Add webhook' }));
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'CRM' } });
    fireEvent.change(screen.getByLabelText('URL'), {
      target: { value: 'https://crm.example/hooks/veil' },
    });
    fireEvent.click(screen.getByRole('radio', { name: 'Pick events' }));
    fireEvent.click(await screen.findByRole('checkbox', { name: /User created/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Add webhook' }));

    expect(await screen.findByText('whsec_test-secret')).toBeTruthy();
    expect(sent).toEqual({
      kind: 'webhook',
      name: 'CRM',
      url: 'https://crm.example/hooks/veil',
      allow_private: false,
      events: ['user.created'],
      enabled: true,
    });
  });
});
