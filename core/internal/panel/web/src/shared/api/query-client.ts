import { MutationCache, QueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';

import { ApiError, isRefusal } from './client';

declare module '@tanstack/react-query' {
  interface Register {
    mutationMeta: {
      /** The screen shows the write's error next to its form, so no toast repeats it. */
      inline?: boolean;
    };
  }
}

const MAX_RETRIES = 3;

/**
 * A QueryClient with the console's defaults: refusals are not retried, and a
 * failed write is toasted once, unless its screen shows the error itself or
 * the API client already reported it (a 403, an expired session).
 */
export function createQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: (failures, error) => failures < MAX_RETRIES && !isRefusal(error) },
    },
    mutationCache: new MutationCache({
      onError: (error, _vars, _result, mutation) => {
        if (mutation.meta?.inline || (error instanceof ApiError && error.reported)) return;
        toast.error(error.message);
      },
    }),
  });
}

/** The one QueryClient for the app; screens add queries against it. */
export const queryClient = createQueryClient();
