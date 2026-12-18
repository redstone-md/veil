import { fireEvent, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

import type { JoinedNode } from '@/shared/api/types';
import { Toaster } from '@/shared/ui/sonner';
import { mockApi, renderApp } from '@/test/render';

import { BulkActions } from './bulk-actions';

const server = mockApi();

const node = (id: string, name: string): JoinedNode => ({
  id,
  name,
  state: 'online',
  created_at: 0,
  remote_addr: '203.0.113.1',
  rate_bps: 0,
  used_month: 0,
  group_ids: ['g1'],
  profile_id: '',
  profile: { state: 'none' },
  country: '',
  region: '',
  traffic: {
    cap_bytes: null,
    alert_pct: null,
    reset_day: 1,
    multiplier: 1,
    used: 0,
    period_start: 0,
    cap_reached: false,
  },
});

/** Opens the Run menu and picks a command, as a pointer would. */
function pick(command: string) {
  fireEvent.pointerDown(screen.getByRole('button', { name: 'Run' }), { button: 0, ctrlKey: false });
  fireEvent.click(screen.getByRole('menuitem', { name: command }));
}

describe('BulkActions', () => {
  it('asks about an update in its own words and names refusals in the console language', async () => {
    server.use(
      http.post('/api/nodes/commands', () =>
        HttpResponse.json({
          results: [
            { node_id: 'n1', command: { id: 'c1' } },
            {
              node_id: 'n2',
              code: 'command_unsupported',
              error: 'de-2 cannot update: update it to this release first',
            },
          ],
        }),
      ),
    );
    renderApp(
      <>
        <BulkActions nodes={[node('n1', 'de-1'), node('n2', 'de-2')]} onClear={() => undefined} />
        <Toaster />
      </>,
    );
    pick('Update');
    expect(await screen.findByText(/installs the latest release/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Update' }));
    expect(
      await screen.findByText('de-2: This node runs an older release. Update it by hand first.'),
    ).toBeTruthy();
  });
});
