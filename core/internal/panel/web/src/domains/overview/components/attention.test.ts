import { describe, expect, it } from 'vite-plus/test';

import type { WorkspaceNode } from '@/shared/api/types';

import { attentionItems } from './attention';

describe('attentionItems', () => {
  it('flags a workspace admin’s offline node, though it carries no version or cap', () => {
    const node: WorkspaceNode = {
      id: 'n1',
      name: 'ams-01',
      state: 'offline',
      created_at: 0,
      group_ids: ['g1'],
      country: '',
      region: '',
    };
    expect(attentionItems([node], [], 'v1', 0).map((a) => a.id)).toEqual(['down:n1']);
  });
});
