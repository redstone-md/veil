import { type QueryKey, useMutation, useQueryClient } from '@tanstack/react-query';

/** How a screen uses a write. */
export type WriteOptions = {
  /** The screen shows the error next to its form, so the console does not toast it too. */
  inline?: boolean;
};

/**
 * A mutation that refreshes the given queries once it succeeds. `done` runs
 * on success, before the refresh, at the mutation level, so it is not lost
 * when the component that started the write has unmounted. A failure is
 * toasted by the query client unless the write is `inline`.
 */
export function useWrite<TVars, TData>(
  write: (vars: TVars) => Promise<TData>,
  invalidates: readonly QueryKey[],
  { done, inline }: WriteOptions & { done?: (data: TData, vars: TVars) => void } = {},
) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: write,
    meta: { inline },
    onSuccess: (data, vars) => {
      done?.(data, vars);
      return Promise.all(invalidates.map((queryKey) => client.invalidateQueries({ queryKey })));
    },
  });
}
