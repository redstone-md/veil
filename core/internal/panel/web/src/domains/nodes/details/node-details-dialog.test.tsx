import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

import type { JoinedNode } from '@/shared/api/types';
import { mockApi, renderApp } from '@/test/render';

import { NodeDetailsDialog } from './node-details-dialog';

const server = mockApi();

const NODE: JoinedNode = {
  id: 'n1',
  name: 'nl1',
  state: 'online',
  created_at: 0,
  remote_addr: '203.0.113.1',
  rate_bps: 0,
  used_month: 0,
  group_ids: ['g1'],
  profile_id: '',
  profile: { state: 'none' },
  country: 'NL',
  region: '',
  traffic: {
    cap_bytes: 2e12,
    alert_pct: null,
    reset_day: 1,
    multiplier: 1,
    used: 0,
    period_start: 0,
    cap_reached: false,
  },
  billing: { provider: '', monthly_cost: null, currency: '', billing_day: null, notes: '' },
};

describe('NodeDetailsDialog', () => {
  it('sends every detail, with the cap in bytes and the currency in upper case', async () => {
    let sent: unknown;
    server.use(
      http.put('/api/nodes/n1/details', async ({ request }) => {
        sent = await request.json();
        return HttpResponse.json(NODE);
      }),
    );
    renderApp(<NodeDetailsDialog node={NODE} open onOpenChange={() => {}} />);
    const dialog = await screen.findByRole('dialog');
    const type = (label: string, value: string) =>
      fireEvent.change(within(dialog).getByLabelText(label), { target: { value } });
    type('Alert at, %', '80');
    type('Consumption multiplier', '1,5');
    type('Provider', 'Hetzner');
    type('Monthly cost', '4.5');
    type('Currency', 'eur');
    type('Renews on day', '3');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(sent).toEqual({
        country: 'NL',
        region: '',
        traffic_cap_bytes: 2e12,
        traffic_alert_pct: 80,
        traffic_reset_day: 1,
        consumption_multiplier: 1.5,
        provider: 'Hetzner',
        monthly_cost: 4.5,
        currency: 'EUR',
        billing_day: 3,
        notes: '',
      }),
    );
  });
});
