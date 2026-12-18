import { useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '@/shared/api/client';
import { KEYS } from '@/shared/api/keys';
import type { Me, Permission } from '@/shared/api/types';
import { keepUsableWorkspace } from '@/shared/state/workspace';

/**
 * The signed-in admin, their role, permissions and workspaces. Each answer
 * first drops a stored workspace filter the admin can no longer use, so no
 * list is read under it, whatever is on screen.
 */
export function useMe() {
  const client = useQueryClient();
  return useQuery({
    queryKey: KEYS.me,
    queryFn: async () => {
      const me = await api<Me>('/api/me');
      keepUsableWorkspace(client, me.workspaces);
      return me;
    },
    staleTime: 60_000,
  });
}

/**
 * Whether the signed-in admin holds a permission. False until /api/me
 * answers, so an action appears once allowed rather than vanishing.
 */
export function useCan(): (perm: Permission) => boolean {
  const permissions = useMe().data?.permissions;
  return (perm) => permissions?.includes(perm) ?? false;
}
