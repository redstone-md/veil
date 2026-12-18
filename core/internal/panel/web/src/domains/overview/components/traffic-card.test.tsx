import { fireEvent, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { useState } from 'react';
import { describe, expect, it } from 'vite-plus/test';

import type { Usage } from '@/domains/usage/types';
import type { RatePoint } from '@/shared/api/types';
import { mockApi, renderApp } from '@/test/render';

import { TrafficCard } from './traffic-card';

const server = mockApi();

describe('TrafficCard', () => {
  it('reads the usage history when a longer range is picked', async () => {
    const asked: string[] = [];
    server.use(
      http.get('/api/usage', ({ request }) => {
        const q = new URL(request.url).searchParams;
        asked.push(`${q.get('scope')} ${q.get('range')}`);
        const usage: Usage = {
          scope: 'fleet',
          range: '7d',
          step: 3600,
          series: [
            { t: 1_797_000_000, bytes: 2e9 },
            { t: 1_797_003_600, bytes: 3e9 },
          ],
          total_bytes: 5e9,
        };
        return HttpResponse.json(usage);
      }),
    );
    renderApp(<TrafficCard live={[]} scope="All nodes" />);
    expect(screen.getByText('All nodes, last two minutes, MB/s')).toBeTruthy();
    expect(asked).toEqual([]);

    fireEvent.click(screen.getByRole('radio', { name: '7 days' }));
    expect(
      await screen.findByText('All nodes, last 7 days, per hour · 5.0 GB carried'),
    ).toBeTruthy();
    expect(asked).toEqual(['fleet 7d']);
  });

  it('leaves out the live view once the overview has no live series', async () => {
    const asked: string[] = [];
    server.use(
      http.get('/api/usage', ({ request }) => {
        asked.push(new URL(request.url).searchParams.get('range') ?? '');
        const usage: Usage = {
          scope: 'fleet',
          range: '24h',
          step: 3600,
          series: [],
          total_bytes: 0,
        };
        return HttpResponse.json(usage);
      }),
    );
    // The overview narrows to a workspace while the card shows the live view.
    function Narrowing() {
      const [live, setLive] = useState<RatePoint[] | undefined>([]);
      return (
        <>
          <button onClick={() => setLive(undefined)}>Narrow</button>
          <TrafficCard live={live} scope="All nodes" />
        </>
      );
    }
    renderApp(<Narrowing />);
    expect(screen.getByRole('radio', { name: '2 min' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Narrow' }));
    expect(await screen.findByText(/^All nodes, last 24 hours · .* carried$/)).toBeTruthy();
    expect(screen.queryByRole('radio', { name: '2 min' })).toBeNull();
    expect(asked).toEqual(['24h']);
  });
});
