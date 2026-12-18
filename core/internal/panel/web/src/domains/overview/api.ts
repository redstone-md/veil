import { queryOptions, useQuery } from '@tanstack/react-query';

import { api, isRefusal } from '@/shared/api/client';
import { KEYS, OVERVIEW_POLL_MS } from '@/shared/api/keys';
import type { Overview, Version } from '@/shared/api/types';

/** One quick retry, so "not answering" shows within a second of a failed poll. */
const OVERVIEW_RETRY_MS = 500;

const overviewQuery = queryOptions({
  queryKey: KEYS.overview,
  queryFn: () => api<Overview>('/api/overview'),
});

/** Totals and the live rate series, polled every few seconds. */
export function useOverview() {
  return useQuery({
    ...overviewQuery,
    refetchInterval: OVERVIEW_POLL_MS,
    retry: (failures, error) => failures < 1 && !isRefusal(error),
    retryDelay: OVERVIEW_RETRY_MS,
  });
}

/**
 * How many users the admin sees, from the overview's totals rather than the
 * whole list. Not polled: user writes refresh the overview, and the
 * overview page polls it while open.
 */
export function useUserCount(enabled: boolean): number | undefined {
  return useQuery({ ...overviewQuery, select: (o) => o.users_total, enabled }).data;
}

/** The panel's own build; it changes only when the panel is upgraded. */
export function useVersion() {
  return useQuery({
    queryKey: KEYS.version,
    queryFn: () => api<Version>('/api/version'),
    staleTime: Infinity,
  });
}
