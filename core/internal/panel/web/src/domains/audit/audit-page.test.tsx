import { fireEvent, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { afterEach, describe, expect, it } from 'vite-plus/test';

import type { AuditEntry, AuditPage as Page } from '@/shared/api/types';
import { useWorkspaceFilter } from '@/shared/state/workspace';
import { mockApi, renderApp } from '@/test/render';

import { auditExportUrl } from './api';
import { AuditPage } from './audit-page';

const server = mockApi();

const entry = (id: number, over: Partial<AuditEntry> = {}): AuditEntry => ({
  id,
  at: 1_797_000_000 - id,
  actor: 'root',
  ip: '203.0.113.7',
  action: 'user.update',
  target: { type: 'user', id: 'u1', label: 'alice' },
  detail: { changes: { quota_bytes: { from: null, to: 1000 } } },
  ...over,
});

describe('AuditPage', () => {
  it('filters by the address, pages back and shows an entry in full', async () => {
    const seen: URLSearchParams[] = [];
    server.use(
      http.get('/api/audit', ({ request }) => {
        const q = new URL(request.url).searchParams;
        seen.push(q);
        const page: Page = q.get('cursor')
          ? {
              items: [
                entry(2, { action: 'auth.login_failed', actor: '', target: undefined, detail: {} }),
              ],
              next_cursor: null,
            }
          : { items: [entry(1)], next_cursor: '1' };
        return HttpResponse.json(page);
      }),
    );
    renderApp(<AuditPage />, '/audit?target=u1&from=2026-12-01&to=2026-12-01');
    expect(await screen.findByText('Edited user')).toBeTruthy();
    expect(seen[0]?.get('target')).toBe('u1');
    expect(seen[0]?.get('since')).toBe(String(Date.UTC(2026, 11, 1) / 1000));
    expect(seen[0]?.get('until')).toBe(String(Date.UTC(2026, 11, 2) / 1000 - 1));

    fireEvent.click(screen.getByRole('button', { name: 'Load older entries' }));
    expect(await screen.findByText('Failed sign-in')).toBeTruthy();
    expect(seen[1]?.get('cursor')).toBe('1');

    fireEvent.click(screen.getByText('Edited user'));
    expect(await screen.findByText('quota_bytes')).toBeTruthy();
    expect(screen.getByText('user.update')).toBeTruthy();
  });
});

describe('auditExportUrl', () => {
  afterEach(() => useWorkspaceFilter.setState({ workspace: '' }));

  it('exports what the list shows, in the chosen workspace', () => {
    useWorkspaceFilter.setState({ workspace: 'ws-acme' });
    const url = new URL(auditExportUrl({ actor: 'root' }, 'csv'), 'http://panel');
    expect(url.pathname).toBe('/api/audit/export');
    expect(Object.fromEntries(url.searchParams)).toEqual({
      actor: 'root',
      format: 'csv',
      workspace: 'ws-acme',
    });
  });
});
