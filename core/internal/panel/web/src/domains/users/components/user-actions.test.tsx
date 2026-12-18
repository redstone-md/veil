import { QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import type { ReactNode } from 'react';
import { toast } from 'sonner';
import { afterEach, describe, expect, it, vi } from 'vite-plus/test';

import { createQueryClient } from '@/shared/api/query-client';
import type { User } from '@/shared/api/types';
import { mockApi } from '@/test/render';

import { useUserActions } from './user-actions';

const server = mockApi();

function wrapper({ children }: { children: ReactNode }) {
  return <QueryClientProvider client={createQueryClient()}>{children}</QueryClientProvider>;
}

const alice: User = {
  id: '00000001',
  name: 'alice',
  workspace: 'default',
  created_at: 0,
  used_bytes: 0,
  status: 'active',
  usage_by_node: [],
  groups: [],
  device_limit: null,
  effective_device_limit: 0,
  devices: 0,
  note: '',
  tags: [],
  reset_strategy: 'month',
};

afterEach(() => vi.restoreAllMocks());

describe('useUserActions', () => {
  it('leaves a request refused whole to the one forbidden toast', async () => {
    const error = vi.spyOn(toast, 'error');
    server.use(
      http.post('/api/users/bulk', () =>
        HttpResponse.json({ error: 'forbidden' }, { status: 403 }),
      ),
    );
    const { result } = renderHook(() => useUserActions(), { wrapper });

    const reached = await act(() => result.current.setStatus([alice], 'revoked'));

    expect(reached).toEqual([]);
    expect(error).toHaveBeenCalledTimes(1);
    expect(error.mock.calls[0]?.[1]).toEqual({ id: 'forbidden' });
  });
});
