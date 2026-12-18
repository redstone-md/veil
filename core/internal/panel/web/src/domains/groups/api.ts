import { queryOptions, useQuery } from '@tanstack/react-query';

import { api, json } from '@/shared/api/client';
import { KEYS, LIST_POLL_MS } from '@/shared/api/keys';
import type { Defaults, Group } from '@/shared/api/types';
import { useWrite } from '@/shared/api/use-write';

const path = (id: string) => `/api/groups/${encodeURIComponent(id)}`;

const groupsQuery = queryOptions({
  queryKey: KEYS.groups,
  queryFn: () => api<Group[]>('/api/groups'),
  refetchInterval: LIST_POLL_MS,
});

/** The groups with their node and user counts. */
export function useGroups() {
  return useQuery(groupsQuery);
}

/** The default group for new users and the default device limit. */
export function useDefaults() {
  return useQuery({ queryKey: KEYS.defaults, queryFn: () => api<Defaults>('/api/defaults') });
}

export function useCreateGroup() {
  return useWrite(
    (body: { name: string; workspace?: string }) =>
      api<Group>('/api/groups', { method: 'POST', ...json(body) }),
    [KEYS.groups],
  );
}

export function useRenameGroup() {
  return useWrite(
    ({ id, name }: { id: string; name: string }) =>
      api<Group>(path(id), { method: 'PATCH', ...json({ name }) }),
    [KEYS.groups],
  );
}

/** Only an empty group that is not the default can go; the server refuses the rest. */
export function useDeleteGroup() {
  return useWrite((id: string) => api<void>(path(id), { method: 'DELETE' }), [KEYS.groups]);
}

export function useSetDefaults() {
  return useWrite(
    (body: Defaults) => api<Defaults>('/api/defaults', { method: 'PUT', ...json(body) }),
    [KEYS.defaults],
  );
}
