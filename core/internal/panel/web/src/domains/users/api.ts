import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, json, withWorkspace } from '@/shared/api/client';
import { KEYS, LIST_POLL_MS } from '@/shared/api/keys';
import type {
  CreateUserBody,
  Device,
  ImportReport,
  PatchUserBody,
  User,
  UserLink,
} from '@/shared/api/types';
import { useWrite, type WriteOptions } from '@/shared/api/use-write';
import { useWorkspaceFilter } from '@/shared/state/workspace';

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

/**
 * How many users the admin sees, without listing them. Under the users key,
 * so user writes refresh it; not polled.
 */
export function useUserCount(enabled: boolean): number | undefined {
  return useQuery({
    queryKey: [...KEYS.users, 'count'],
    queryFn: () => api<{ total: number }>('/api/users/count'),
    select: (c) => c.total,
    enabled,
  }).data;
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

export function useCreateUser(options?: WriteOptions) {
  return useWrite(
    (body: CreateUserBody) => api<User>('/api/users', { method: 'POST', ...json(body) }),
    AFFECTED,
    options,
  );
}

/** A patch to one user. */
export type UserPatch = PatchUserBody & { id: string };

const patchUser = ({ id, ...body }: UserPatch) =>
  api<User>(path(id), { method: 'PATCH', ...json(body) });
const resetUsage = (id: string) => api<User>(`${path(id)}/reset-usage`, { method: 'POST' });
const deleteUser = (id: string) => api<void>(path(id), { method: 'DELETE' });

/** One user's part of a bulk write: refused when error is set, with the reason. */
export type UserResult = { id: string; error?: string };

/**
 * Writes to each user, one request each, and answers every user's outcome
 * rather than stopping at the first refusal, so the lists always refresh. A
 * server bulk endpoint can take its place without changing what callers get.
 */
function eachUser<T>(
  items: readonly T[],
  idOf: (item: T) => string,
  write: (item: T) => Promise<unknown>,
): Promise<UserResult[]> {
  return Promise.all(
    items.map(async (item): Promise<UserResult> => {
      const id = idOf(item);
      try {
        await write(item);
        return { id };
      } catch (e) {
        return { id, error: e instanceof Error ? e.message : String(e) };
      }
    }),
  );
}

export function usePatchUser(options?: WriteOptions) {
  return useWrite(patchUser, AFFECTED, options);
}

export function usePatchUsers() {
  return useWrite((patches: UserPatch[]) => eachUser(patches, (p) => p.id, patchUser), AFFECTED);
}

/** Resets the user's key pair; the users key also covers their cached links. */
export function useResetKey() {
  return useWrite(
    (id: string) => api<User>(`${path(id)}/reset-key`, { method: 'POST' }),
    [KEYS.users],
  );
}

/** Zeroes each user's traffic and starts a new usage period. */
export function useResetUsages() {
  return useWrite((ids: string[]) => eachUser(ids, (id) => id, resetUsage), AFFECTED);
}

/** The file formats of export and import. */
export type UserFileFormat = 'csv' | 'json';

/** Where the browser downloads every user as a file; carries no private keys. */
export const exportUrl = (format: UserFileFormat) =>
  withWorkspace(`/api/users/export?format=${format}`);

/**
 * Creates a user for each row of a CSV or JSON file; a dry run only checks
 * the rows. The users go in the workspace the console is filtered to.
 */
export function useImportUsers(options?: WriteOptions) {
  return useWrite(
    (body: { format: UserFileFormat; data: string; dry_run: boolean }) => {
      const workspace = useWorkspaceFilter.getState().workspace || undefined;
      return api<ImportReport>('/api/users/import', {
        method: 'POST',
        ...json({ ...body, workspace }),
      });
    },
    AFFECTED,
    options,
  );
}

export function useDeleteUsers() {
  return useWrite((ids: string[]) => eachUser(ids, (id) => id, deleteUser), AFFECTED);
}

/** Forgets one of the user's devices; its row leaves the list as soon as the server agrees. */
export function useRemoveDevice(userId: string) {
  const client = useQueryClient();
  return useWrite(
    (deviceId: string) =>
      api<void>(`${path(userId)}/devices/${encodeURIComponent(deviceId)}`, { method: 'DELETE' }),
    [KEYS.users],
    {
      done: (_, deviceId) =>
        client.setQueryData<Device[]>(devicesKey(userId), (list) =>
          list?.filter((d) => d.id !== deviceId),
        ),
    },
  );
}
