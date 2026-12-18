import { describe, expect, it } from 'vite-plus/test';

import { formatRoleMap, parseRoleMap } from './role-map';

describe('role map text', () => {
  it('round-trips panel and workspace roles, keeping colons in group names', () => {
    const map = [
      { group: 'veil-owners', role: 'owner' as const },
      { group: 'cn=ops,ou=groups:eu', role: 'operator' as const, workspace: 'ws_eu' },
    ];
    expect(parseRoleMap(formatRoleMap(map))).toEqual(map);
    expect(parseRoleMap('no colon here\n\n  : viewer')).toEqual([]);
  });
});
