import { fireEvent, screen, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { useState } from 'react';
import { describe, expect, it } from 'vite-plus/test';

import type { User } from '@/shared/api/types';
import { mockApi, renderApp } from '@/test/render';

import { EditUserDialog } from './edit-user-dialog';

const server = mockApi();

const ALICE: User = {
  id: 'u1',
  name: 'alice',
  workspace: 'default',
  created_at: 0,
  used_bytes: 0,
  status: 'active',
  usage_by_node: [],
  groups: ['g1'],
  device_limit: null,
  effective_device_limit: 0,
  devices: 0,
  note: '',
  tags: [],
  reset_strategy: 'month',
};

/** The dialog behind a button that opens it again, as the user sheet has. */
function Harness() {
  const [open, setOpen] = useState(true);
  return (
    <>
      <button onClick={() => setOpen(true)}>Reopen</button>
      <EditUserDialog user={ALICE} groups={[]} fleet={false} open={open} onOpenChange={setOpen} />
    </>
  );
}

describe('EditUserDialog', () => {
  it('opens again without the last attempt’s error', async () => {
    server.use(
      http.patch('/api/users/u1', () => HttpResponse.json({ error: 'bad_quota' }, { status: 400 })),
    );
    renderApp(<Harness />);
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
    expect(await within(dialog).findByText('The traffic limit cannot be negative.')).toBeTruthy();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    fireEvent.click(screen.getByRole('button', { name: 'Reopen' }));
    const again = await screen.findByRole('dialog');
    expect(within(again).queryByText('The traffic limit cannot be negative.')).toBeNull();
  });
});
