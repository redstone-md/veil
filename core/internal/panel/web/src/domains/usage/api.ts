import { keepPreviousData, useQuery } from '@tanstack/react-query';

import { api } from '@/shared/api/client';
import { KEYS } from '@/shared/api/keys';
import type { TopUsers, Usage, UsageRange, UsageScope } from './types';

/** History moves at most once a minute; refetching more often shows nothing new. */
const USAGE_REFRESH_MS = 60_000;

/** The traffic of the fleet, a node or a user over a range, from GET /api/usage. */
export function useUsage(scope: UsageScope, range: UsageRange, id = '', enabled = true) {
  const params = new URLSearchParams({ scope, range, ...(id ? { id } : {}) });
  return useQuery({
    queryKey: [...KEYS.usage, scope, id, range],
    queryFn: () => api<Usage>(`/api/usage?${params.toString()}`),
    refetchInterval: USAGE_REFRESH_MS,
    placeholderData: keepPreviousData,
    enabled,
  });
}

/** The users with the most traffic over a range. */
export function useTopUsers(range: UsageRange, limit: number, enabled = true) {
  return useQuery({
    queryKey: [...KEYS.usage, 'top', range, limit],
    queryFn: () => api<TopUsers>(`/api/usage/top?range=${range}&limit=${limit}`),
    refetchInterval: USAGE_REFRESH_MS,
    enabled,
  });
}
