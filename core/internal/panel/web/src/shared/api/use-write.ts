import { type QueryKey, useMutation, useQueryClient } from '@tanstack/react-query';

/**
 * A mutation that refreshes the given queries once it succeeds. `done` runs
 * on success, before the refresh, at the mutation level, so it is not lost
 * when the component that started the write has unmounted.
 */
export function useWrite<TVars, TData>(
  write: (vars: TVars) => Promise<TData>,
  invalidates: readonly QueryKey[],
  done?: (data: TData, vars: TVars) => void,
) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: write,
    onSuccess: (data, vars) => {
      done?.(data, vars);
      return Promise.all(invalidates.map((queryKey) => client.invalidateQueries({ queryKey })));
    },
  });
}
