import { useInfiniteQuery, useQuery } from '@tanstack/react-query';

import { api, withWorkspace } from '@/shared/api/client';
import { KEYS } from '@/shared/api/keys';
import type { AuditFilter, AuditPage } from '@/shared/api/types';

/** Entries per page of the audit log. */
export const AUDIT_PAGE = 50;

/** The query string of a filter, without empty fields. */
export function auditParams(filter: AuditFilter, extra: Record<string, string> = {}): string {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(filter)) {
    if (value !== undefined && value !== '') params.set(key, String(value));
  }
  for (const [key, value] of Object.entries(extra)) params.set(key, value);
  return params.toString();
}

/** The audit log under a filter, newest first, a page at a time. */
export function useAuditLog(filter: AuditFilter) {
  return useInfiniteQuery({
    queryKey: [...KEYS.audit, filter],
    queryFn: ({ pageParam }) =>
      api<AuditPage>(
        `/api/audit?${auditParams(filter, { limit: String(AUDIT_PAGE), ...(pageParam ? { cursor: pageParam } : {}) })}`,
      ),
    initialPageParam: '',
    getNextPageParam: (last) => last.next_cursor ?? undefined,
  });
}

/** The latest few entries about one target, for its sheet. */
export function useRecentActivity(target: string, enabled: boolean, limit = 5) {
  return useQuery({
    queryKey: [...KEYS.audit, 'recent', target],
    queryFn: () =>
      api<AuditPage>(`/api/audit?${auditParams({ target }, { limit: String(limit) })}`),
    enabled,
  });
}

/** Where the browser downloads the filtered log, narrowed to the console's workspace as the list is. */
export const auditExportUrl = (filter: AuditFilter, format: 'csv' | 'json') =>
  withWorkspace(`/api/audit/export?${auditParams(filter, { format })}`);
