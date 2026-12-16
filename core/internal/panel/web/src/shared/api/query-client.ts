import { QueryClient } from '@tanstack/react-query';

import { isRefusal } from './client';

const MAX_RETRIES = 3;

/** The one QueryClient for the app; screens add queries against it. Refusals are not retried. */
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: (failures, error) => failures < MAX_RETRIES && !isRefusal(error) },
  },
});
