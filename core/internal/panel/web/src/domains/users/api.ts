import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, json, reason, withWorkspace } from '@/shared/api/client';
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

/** One user's part of a bulk write: refused when error is set, with the reason in the panel's words. */
export type UserResult = { id: string; error?: string };

/** What POST /api/users/bulk does to each user it is given. */
type BulkAction =
  | { action: 'patch'; patch: PatchUserBody }
  | { action: 'reset_usage' }
  | { action: 'delete' };

/** A user's outcome in a bulk answer; a code or an error means the user was refused. */
type BulkOutcome = { id: string; code?: string; error?: string };

/** The most users one bulk request takes. */
const BULK_LIMIT = 1000;

/** Each of the users refused for the reason their whole request failed with. */
function refuseAll(ids: readonly string[], e: unknown): UserResult[] {
  const error = e instanceof Error ? e.message : String(e);
  return ids.map((id) => ({ id, error }));
}

/** A bulk outcome in the panel's words: a known code translated, any other reason as it is. */
function resultOf({ id, code, error }: BulkOutcome): UserResult {
  const refusal = code ?? error;
  return refusal === undefined ? { id } : { id, error: reason(refusal) };
}

/**
 * Applies one action to every user through POST /api/users/bulk, a request
 * per 1000 users. It answers every user's outcome and never rejects: a
 * request refused as a whole refuses each of its users with its reason, so
 * callers can always report and the lists always refresh.
 */
async function bulk(ids: readonly string[], action: BulkAction): Promise<UserResult[]> {
  const batches: string[][] = [];
  for (let i = 0; i < ids.length; i += BULK_LIMIT) batches.push(ids.slice(i, i + BULK_LIMIT));
  const answers = await Promise.all(
    batches.map((batch) =>
      api<{ results: BulkOutcome[] }>('/api/users/bulk', {
        method: 'POST',
        ...json({ ...action, ids: batch }),
      }).then(
        ({ results }) => results.map(resultOf),
        (e: unknown) => refuseAll(batch, e),
      ),
    ),
  );
  return answers.flat();
}

/**
 * Sends each user their own patch, one request each, for writes that differ
 * per user (an expiry pushed from each user's own, a tag added to each
 * user's list). Answers every user's outcome like `bulk`.
 */
async function patchEach(patches: readonly UserPatch[]): Promise<UserResult[]> {
  const answers = await Promise.all(
    patches.map((patch) =>
      patchUser(patch).then(
        (): UserResult[] => [{ id: patch.id }],
        (e: unknown) => refuseAll([patch.id], e),
      ),
    ),
  );
  return answers.flat();
}

export function usePatchUser(options?: WriteOptions) {
  return useWrite(patchUser, AFFECTED, options);
}

/** Gives every user the same patch. */
export function usePatchUsers() {
  return useWrite(
    ({ ids, patch }: { ids: string[]; patch: PatchUserBody }) =>
      bulk(ids, { action: 'patch', patch }),
    AFFECTED,
  );
}

/** Gives each user their own patch. */
export function usePatchEachUser() {
  return useWrite(patchEach, AFFECTED);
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
  return useWrite((ids: string[]) => bulk(ids, { action: 'reset_usage' }), AFFECTED);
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
  return useWrite((ids: string[]) => bulk(ids, { action: 'delete' }), AFFECTED);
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
