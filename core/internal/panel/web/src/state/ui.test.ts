import { describe, expect, it } from 'vite-plus/test';

import { signedInAt } from './ui';

describe('signedInAt', () => {
  it('starts signed out only on the sign-in page', () => {
    expect(signedInAt('/login')).toBe(false);
    expect(signedInAt('/')).toBe(true);
    expect(signedInAt('/nodes')).toBe(true);
  });
});
