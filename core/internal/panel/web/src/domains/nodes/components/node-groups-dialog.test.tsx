import { fireEvent, screen, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { useState } from 'react';
import { describe, expect, it } from 'vite-plus/test';

import type { JoinedNode } from '@/shared/api/types';
import { mockApi, renderApp } from '@/test/render';

import { NodeGroupsDialog } from './node-groups-dialog';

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
};

/** The dialog behind a button that opens it again, as the node inspector has. */
function Harness() {
  const [open, setOpen] = useState(true);
  return (
    <>
      <button onClick={() => setOpen(true)}>Reopen</button>
      <NodeGroupsDialog
        node={NODE}
        groups={[{ id: 'g1', name: 'Home', workspace: 'default', nodes: 1, users: 0 }]}
        open={open}
        onOpenChange={setOpen}
      />
    </>
  );
}

describe('NodeGroupsDialog', () => {
  it('opens again without the last attempt’s error', async () => {
    server.use(
      http.patch('/api/nodes/n1', () =>
        HttpResponse.json({ error: 'group_required' }, { status: 400 }),
      ),
    );
    renderApp(<Harness />);
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByText('Choose a group.')).toBeTruthy();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    fireEvent.click(screen.getByRole('button', { name: 'Reopen' }));
    const again = await screen.findByRole('dialog');
    expect(within(again).queryByText('Choose a group.')).toBeNull();
  });
});
