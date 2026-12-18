import { useQuery } from '@tanstack/react-query';

import { api, json } from '@/shared/api/client';
import { KEYS } from '@/shared/api/keys';
import type { Defaults } from '@/shared/api/types';
import { useWrite, type WriteOptions } from '@/shared/api/use-write';

/** The panel-wide defaults: the group and device limit of new users, and the retention periods. */
export function useDefaults() {
  return useQuery({ queryKey: KEYS.defaults, queryFn: () => api<Defaults>('/api/defaults') });
}

export function useSetDefaults(options?: WriteOptions) {
  return useWrite(
    (body: Defaults) => api<Defaults>('/api/defaults', { method: 'PUT', ...json(body) }),
    [KEYS.defaults],
    options,
  );
}
