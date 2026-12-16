import { useMutation, useQueryClient } from '@tanstack/react-query';

import { api, json, LOGIN_PATH } from '@/shared/api/client';
import type { Credentials } from '@/shared/api/types';
import { useUi } from '@/shared/state/ui';

export function useLogin() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (credentials: Credentials) =>
      api<void>(LOGIN_PATH, { method: 'POST', ...json(credentials) }),
    onSuccess: async () => {
      await client.invalidateQueries();
      useUi.getState().setSignedIn(true);
    },
  });
}

export function useLogout() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: () => api<void>('/api/logout', { method: 'POST' }),
    onSuccess: () => {
      useUi.getState().setSignedIn(false);
      client.clear();
    },
  });
}
