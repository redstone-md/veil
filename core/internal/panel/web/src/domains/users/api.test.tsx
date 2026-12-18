import { QueryClientProvider } from '@tanstack/react-query';
import { renderHook } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import type { ReactNode } from 'react';
import { describe, expect, it } from 'vite-plus/test';

import { createQueryClient } from '@/shared/api/query-client';
import { mockApi } from '@/test/render';

import { useDeleteUsers } from './api';

const server = mockApi();

function wrapper({ children }: { children: ReactNode }) {
  return <QueryClientProvider client={createQueryClient()}>{children}</QueryClientProvider>;
}

type Bulk = { action: string; ids: string[] };

describe('bulk user writes', () => {
  it('send at most 1000 users a request and answer every user', async () => {
    const asked: Bulk[] = [];
    server.use(
      http.post('/api/users/bulk', async ({ request }) => {
        const body = (await request.json()) as Bulk;
        asked.push(body);
        if (body.ids.length < 1000) {
          return HttpResponse.json({ error: 'boom' }, { status: 500 });
        }
        return HttpResponse.json({
          results: body.ids.map((id) => (id === 'u7' ? { id, code: 'not_found' } : { id })),
        });
      }),
    );
    const ids = Array.from({ length: 1001 }, (_, i) => `u${i}`);
    const { result } = renderHook(() => useDeleteUsers(), { wrapper });

    const results = await result.current.mutateAsync(ids);

    expect(asked.every((b) => b.action === 'delete')).toBe(true);
    expect(asked.map((b) => b.ids.length).sort((a, b) => b - a)).toEqual([1000, 1]);
    expect(results).toHaveLength(1001);
    expect(results.filter((r) => r.error === undefined)).toHaveLength(999);
    expect(results.find((r) => r.id === 'u7')?.error).toBe(
      'It no longer exists or is outside your workspaces.',
    );
    expect(results.find((r) => r.id === 'u1000')?.error).toBe('boom');
  });

  it("put each refusal code in the panel's words, and an unknown one in generic ones", async () => {
    const codes: Record<string, string> = {
      a: 'no_private_key',
      b: 'internal_error',
      c: 'workspace_user_limit',
      d: 'brand_new_code',
    };
    server.use(
      http.post('/api/users/bulk', async ({ request }) => {
        const { ids } = (await request.json()) as Bulk;
        return HttpResponse.json({ results: ids.map((id) => ({ id, code: codes[id] })) });
      }),
    );
    const { result } = renderHook(() => useDeleteUsers(), { wrapper });

    const results = await result.current.mutateAsync(['a', 'b', 'c', 'd', 'e']);

    expect(Object.fromEntries(results.map((r) => [r.id, r.error]))).toEqual({
      a: 'This user has no stored key yet. Reset the key to make one.',
      b: 'The panel failed on its side. Its log has the details.',
      c: 'This workspace has reached its user limit.',
      d: 'The panel refused this (brand_new_code).',
      e: undefined,
    });
  });
});
