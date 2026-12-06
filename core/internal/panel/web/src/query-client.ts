import { QueryClient } from '@tanstack/preact-query';

import { isRefusal } from './api/client';

const MAX_RETRIES = 3;

/** The one QueryClient for the app; screens add queries against it. Refusals are not retried. */
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: (failures, error) => failures < MAX_RETRIES && !isRefusal(error) },
  },
});
