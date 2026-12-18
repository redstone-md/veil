import { screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vite-plus/test';

import { useNodes } from '@/domains/nodes/api';
import type { Node } from '@/shared/api/types';
import { mockApi, renderApp } from '@/test/render';

import { useMode } from './mode';

const server = mockApi();

const joined = (id: string): Node => ({
  id,
  name: id,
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
const waiting: Node = {
  id: 'join-1',
  name: 'new',
  state: 'waiting',
  expires_at: 0,
  group_ids: ['g1'],
};

function Probe() {
  const mode = useMode();
  const loaded = useNodes().data !== undefined;
  // Fleet is also the loading state, so the probe says when the list has arrived.
  return <p>{loaded ? mode : 'loading'}</p>;
}

describe('useMode', () => {
  it('stays single while the second node has not joined', async () => {
    server.use(http.get('/api/nodes', () => HttpResponse.json([joined('a'), waiting])));
    renderApp(<Probe />);
    expect(await screen.findByText('single')).toBeTruthy();
  });

  it('turns to fleet once two nodes have joined', async () => {
    server.use(http.get('/api/nodes', () => HttpResponse.json([joined('a'), joined('b')])));
    renderApp(<Probe />);
    expect(await screen.findByText('fleet')).toBeTruthy();
  });
});
