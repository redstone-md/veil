import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, json } from '@/shared/api/client';
import { KEYS, LIST_POLL_MS } from '@/shared/api/keys';
import type { CreateUserBody, Device, PatchUserBody, User, UserLink } from '@/shared/api/types';
import { useWrite } from '@/shared/api/use-write';

const path = (id: string) => `/api/users/${encodeURIComponent(id)}`;

const usersQuery = queryOptions({
  queryKey: KEYS.users,
  queryFn: () => api<User[]>('/api/users'),
  refetchInterval: LIST_POLL_MS,
});

export function useUsers() {
  return useQuery(usersQuery);
}

/** One user from the list; idle without an ID. */
export function useUser(id: string | undefined) {
  return useQuery({
    ...usersQuery,
    select: (users: User[]) => users.find((u) => u.id === id),
    enabled: id !== undefined,
  });
}

const devicesKey = (id: string) => [...KEYS.users, id, 'devices'];

/** The devices that have connected with the user's key. */
export function useUserDevices(id: string) {
  return useQuery({
    queryKey: devicesKey(id),
    queryFn: () => api<Device[]>(`${path(id)}/devices`),
  });
}

/**
 * The user's link, carrying every node of their groups. Dropped from memory
 * as soon as nothing shows it, since it carries the user's private key. A
 * refusal (409: their groups have no nodes) is the answer, not a failure.
 */
export function useUserLink(id: string) {
  return useQuery({
    queryKey: [...KEYS.users, id, 'link'],
    queryFn: () => api<UserLink>(`${path(id)}/link`),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });
}

const AFFECTED = [KEYS.users, KEYS.overview, KEYS.groups];

export function useCreateUser() {
  return useWrite(
    (body: CreateUserBody) => api<User>('/api/users', { method: 'POST', ...json(body) }),
    AFFECTED,
  );
}

export function usePatchUser() {
  return useWrite(
    ({ id, ...body }: PatchUserBody & { id: string }) =>
      api<User>(path(id), { method: 'PATCH', ...json(body) }),
    AFFECTED,
  );
}

/** Patches many users, one request each; the lists refresh once at the end. */
export function usePatchUsers() {
  return useWrite(
    (patches: (PatchUserBody & { id: string })[]) =>
      Promise.all(
        patches.map(({ id, ...body }) => api<User>(path(id), { method: 'PATCH', ...json(body) })),
      ),
    AFFECTED,
  );
}

/** Resets the user's key pair; the users key also covers their cached links. */
export function useResetKey() {
  return useWrite(
    (id: string) => api<User>(`${path(id)}/reset-key`, { method: 'POST' }),
    [KEYS.users],
  );
}

export function useDeleteUsers() {
  return useWrite(
    (ids: string[]) => Promise.all(ids.map((id) => api<void>(path(id), { method: 'DELETE' }))),
    AFFECTED,
  );
}

/** Forgets one of the user's devices; its row leaves the list as soon as the server agrees. */
export function useRemoveDevice(userId: string) {
  const client = useQueryClient();
  return useWrite(
    (deviceId: string) =>
      api<void>(`${path(userId)}/devices/${encodeURIComponent(deviceId)}`, { method: 'DELETE' }),
    [KEYS.users],
    (_, deviceId) =>
      client.setQueryData<Device[]>(devicesKey(userId), (list) =>
        list?.filter((d) => d.id !== deviceId),
      ),
  );
}
