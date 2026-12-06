import { QueryClient } from '@tanstack/preact-query';

/** The one QueryClient for the app; screens add queries against it. */
export const queryClient = new QueryClient();
