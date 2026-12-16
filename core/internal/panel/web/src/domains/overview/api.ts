import { useQuery } from '@tanstack/react-query';

import { api, isRefusal } from '@/shared/api/client';
import { KEYS, OVERVIEW_POLL_MS } from '@/shared/api/keys';
import type { Overview, Version } from '@/shared/api/types';

/** One quick retry, so "not answering" shows within a second of a failed poll. */
const OVERVIEW_RETRY_MS = 500;

/** Totals and the live rate series, polled every few seconds. */
export function useOverview() {
  return useQuery({
    queryKey: KEYS.overview,
    queryFn: () => api<Overview>('/api/overview'),
    refetchInterval: OVERVIEW_POLL_MS,
    retry: (failures, error) => failures < 1 && !isRefusal(error),
    retryDelay: OVERVIEW_RETRY_MS,
  });
}

/** The panel's own build; it changes only when the panel is upgraded. */
export function useVersion() {
  return useQuery({
    queryKey: KEYS.version,
    queryFn: () => api<Version>('/api/version'),
    staleTime: Infinity,
  });
}
