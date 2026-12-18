import { useQuery } from '@tanstack/react-query';

import { api } from '@/shared/api/client';
import { KEYS } from '@/shared/api/keys';
import type { Version } from '@/shared/api/types';

/** The panel's own build; it changes only when the panel is upgraded. */
export function useVersion() {
  return useQuery({
    queryKey: KEYS.version,
    queryFn: () => api<Version>('/api/version'),
    staleTime: Infinity,
  });
}
