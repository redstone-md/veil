import { QueryClientProvider } from '@tanstack/preact-query';

import { queryClient } from './query-client';

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <main style={{ padding: 'var(--space-8)' }}>
        <h1 style={{ font: '600 var(--text-20) / var(--leading-20) var(--sans)', margin: 0 }}>
          Veil panel
        </h1>
      </main>
    </QueryClientProvider>
  );
}
