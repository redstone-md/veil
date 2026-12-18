import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vite-plus/test';

import type { WorkspaceNode } from '@/shared/api/types';

import { CountriesCard } from './countries-card';

const node = (id: string, region: string, state: WorkspaceNode['state']): WorkspaceNode => ({
  id,
  name: id,
  state,
  created_at: 0,
  group_ids: ['g1'],
  country: 'NL',
  region,
});

describe('CountriesCard', () => {
  it('counts the nodes of each region under its country', () => {
    render(
      <CountriesCard
        nodes={[
          node('ams-1', 'Amsterdam', 'online'),
          node('ams-2', 'Amsterdam', 'offline'),
          node('rtm', 'Rotterdam', 'online'),
        ]}
      />,
    );
    const row = (name: string) => screen.getByText(name).closest('li')?.textContent;
    expect(row('Amsterdam')).toContain('1 of 2 online');
    expect(row('Rotterdam')).toContain('1 of 1 online');
  });
});
