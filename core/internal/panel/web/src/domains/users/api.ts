import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, ApiError, json, withWorkspace, wordsOrGeneric } from '@/shared/api/client';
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
 * refusal (409: their groups have no nodes, or the panel holds no key of
 * theirs) is the answer, not a failure.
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
type UserPatch = PatchUserBody & { id: string };

const patchUser = ({ id, ...body }: UserPatch) =>
  api<User>(path(id), { method: 'PATCH', ...json(body) });

/**
 * One user's part of a bulk write: refused when error is set, with the
 * reason in the panel's words. reported means the API client has already
 * told the operator (the request was refused whole, as a 403 is).
 */
export type UserResult = { id: string; error?: string; reported?: boolean };

/**
 * What POST /api/users/bulk does to each user it is given. Extending and
 * tagging work from each user as the panel stores it, not from this copy.
 */
type BulkAction =
  | { action: 'patch'; patch: PatchUserBody }
  | { action: 'extend'; days: number }
  | { action: 'add_tags'; tags: string[] }
  | { action: 'reset_usage' }
  | { action: 'delete' };

/** A user's outcome in a bulk answer; a code means the user was refused. */
type BulkOutcome = { id: string; code?: string };

/** The most users one bulk request takes (maxBulkUsers in core/internal/panel/users_bulk.go). */
const BULK_LIMIT = 1000;

/** Each of the users refused for the reason their whole request failed with. */
function refuseAll(ids: readonly string[], e: unknown): UserResult[] {
  const error = e instanceof Error ? e.message : String(e);
  const reported = e instanceof ApiError && e.reported;
  return ids.map((id) => ({ id, error, reported }));
}

/** A bulk outcome with its refusal, if any, in the panel's words. */
function resultOf({ id, code }: BulkOutcome): UserResult {
  return code ? { id, error: wordsOrGeneric(code) } : { id };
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

/** Gives each user days more: on hold, or past the later of now and their expiry. */
export function useExtendUsers() {
  return useWrite(
    ({ ids, days }: { ids: string[]; days: number }) => bulk(ids, { action: 'extend', days }),
    AFFECTED,
  );
}

/** Adds a tag to each user's own tags. */
export function useTagUsers() {
  return useWrite(
    ({ ids, tag }: { ids: string[]; tag: string }) =>
      bulk(ids, { action: 'add_tags', tags: [tag] }),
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
