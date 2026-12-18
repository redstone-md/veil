import { describe, expect, it } from 'vite-plus/test';

import type { WorkspaceNode } from '@/shared/api/types';

import { ANY_PLACE, inPlace, placeKey, placesOf } from './country-filter';

const node = (id: string, country: string, region: string): WorkspaceNode => ({
  id,
  name: id,
  state: 'online',
  created_at: 0,
  group_ids: ['g1'],
  country,
  region,
});

const nodes = [
  node('ams', 'NL', 'Amsterdam'),
  node('rtm', 'NL', 'Rotterdam'),
  node('nl', 'NL', ''),
  node('fra', 'DE', 'Frankfurt'),
  node('nowhere', '', 'Lab'),
];

describe('the place filter', () => {
  it('lists the countries by name, each with its regions', () => {
    expect(placesOf(nodes)).toEqual([
      { country: 'DE', regions: ['Frankfurt'] },
      { country: 'NL', regions: ['Amsterdam', 'Rotterdam'] },
    ]);
  });

  it('keeps a whole country, or one region of it', () => {
    const kept = (place: string) => nodes.filter((n) => inPlace(n, place)).map((n) => n.id);
    expect(kept(ANY_PLACE)).toEqual(['ams', 'rtm', 'nl', 'fra', 'nowhere']);
    expect(kept(placeKey('NL'))).toEqual(['ams', 'rtm', 'nl']);
    expect(kept(placeKey('NL', 'Amsterdam'))).toEqual(['ams']);
  });
});
