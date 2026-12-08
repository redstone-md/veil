import {
  type QueryKey,
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/preact-query';

import { useUi } from '../state/ui';
import { api, isRefusal, json, LOGIN_PATH } from './client';
import type {
  CreateUserBody,
  Credentials,
  Defaults,
  Device,
  Group,
  JoinCommand,
  JoinedNode,
  Node,
  Overview,
  PatchUserBody,
  User,
  UserLink,
  Version,
} from './types';

const OVERVIEW: QueryKey = ['overview'];
const USERS: QueryKey = ['users'];
const NODES: QueryKey = ['nodes'];
const GROUPS: QueryKey = ['groups'];
const DEFAULTS: QueryKey = ['defaults'];

const OVERVIEW_POLL_MS = 5_000;
const LIST_POLL_MS = 10_000;
/** One quick retry, so "not answering" shows within a second of a failed poll. */
const OVERVIEW_RETRY_MS = 500;

export function useOverview() {
  return useQuery({
    queryKey: OVERVIEW,
    queryFn: () => api<Overview>('/api/overview'),
    refetchInterval: OVERVIEW_POLL_MS,
    retry: (failures, error) => failures < 1 && !isRefusal(error),
    retryDelay: OVERVIEW_RETRY_MS,
  });
}

const usersQuery = queryOptions({
  queryKey: USERS,
  queryFn: () => api<User[]>('/api/users'),
  refetchInterval: LIST_POLL_MS,
});

export function useUsers() {
  return useQuery(usersQuery);
}

/** One user from the list, for a dialog about them; idle without an ID. */
export function useUser(id: string | undefined) {
  return useQuery({
    ...usersQuery,
    select: (users: User[]) => users.find((u) => u.id === id),
    enabled: id !== undefined,
  });
}

const nodesQuery = queryOptions({
  queryKey: NODES,
  queryFn: () => api<Node[]>('/api/nodes'),
  refetchInterval: LIST_POLL_MS,
});

export function useNodes() {
  return useQuery(nodesQuery);
}

export const isJoined = (node: Node): node is JoinedNode => node.state !== 'waiting';

const toNamePairs = (nodes: Node[]) => nodes.filter(isJoined).map((n) => [n.id, n.name] as const);

/**
 * Joined node ID and name pairs from the nodes list. Structural sharing keeps
 * the same array while names are unchanged, so polls that only move rates or
 * poll times re-render nothing.
 */
export function useNodeNames() {
  return useQuery({ ...nodesQuery, select: toNamePairs });
}

const groupsQuery = queryOptions({
  queryKey: GROUPS,
  queryFn: () => api<Group[]>('/api/groups'),
  refetchInterval: LIST_POLL_MS,
});

/** The groups with their node and user counts. */
export function useGroups() {
  return useQuery(groupsQuery);
}

const toOptions = (groups: Group[]) => groups.map((g) => ({ value: g.id, label: g.name }));

/**
 * The groups as picker options. Structural sharing keeps the same array
 * while names are unchanged, so polls that only move counts re-render nothing.
 */
export function useGroupOptions() {
  return useQuery({ ...groupsQuery, select: toOptions });
}

/** The default group for new users and the default device limit. */
export function useDefaults() {
  return useQuery({ queryKey: DEFAULTS, queryFn: () => api<Defaults>('/api/defaults') });
}

const devicesKey = (id: string): QueryKey => [...USERS, id, 'devices'];

/** The devices that have connected with the user's key. */
export function useUserDevices(id: string) {
  return useQuery({
    queryKey: devicesKey(id),
    queryFn: () => api<Device[]>(`/api/users/${encodeURIComponent(id)}/devices`),
  });
}

/** The panel's own build; it changes only when the panel is upgraded. */
export function useVersion() {
  return useQuery({
    queryKey: ['version'],
    queryFn: () => api<Version>('/api/version'),
    staleTime: Infinity,
  });
}

/**
 * The user's link, carrying every node of their groups. Fetched once per
 * dialog open and dropped from memory as soon as the dialog closes, since the
 * link carries the user's private key. A refusal (409: their groups have no
 * nodes) is the answer, not something to retry.
 */
export function useUserLink(id: string) {
  return useQuery({
    queryKey: [...USERS, id, 'link'],
    queryFn: () => api<UserLink>(`/api/users/${encodeURIComponent(id)}/link`),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });
}

/**
 * A mutation that refreshes the given queries once it succeeds. `done` runs
 * on success at the mutation level, unlike mutate()'s own callbacks, which
 * are dropped while the caller is not yet subscribed (Preact subscribes after
 * paint, so a click right after a row renders would lose them).
 */
function useWrite<TVars, TData>(
  write: (vars: TVars) => Promise<TData>,
  invalidates: readonly QueryKey[],
  done?: (data: TData) => void,
) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: write,
    onSuccess: (data) => {
      done?.(data);
      return Promise.all(invalidates.map((queryKey) => client.invalidateQueries({ queryKey })));
    },
  });
}

export function useCreateUser() {
  return useWrite(
    (body: CreateUserBody) => api<User>('/api/users', { method: 'POST', ...json(body) }),
    [USERS, OVERVIEW, GROUPS],
  );
}

export function usePatchUser() {
  return useWrite(
    ({ id, ...body }: PatchUserBody & { id: string }) =>
      api<User>(`/api/users/${encodeURIComponent(id)}`, { method: 'PATCH', ...json(body) }),
    [USERS, OVERVIEW, GROUPS],
  );
}

/** Resets the user's key pair; ['users'] also covers their cached links. */
export function useResetKey() {
  return useWrite(
    (id: string) => api<User>(`/api/users/${encodeURIComponent(id)}/reset-key`, { method: 'POST' }),
    [USERS],
  );
}

export function useDeleteUser() {
  return useWrite(
    (id: string) => api<void>(`/api/users/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    [USERS, OVERVIEW, GROUPS],
  );
}

/** A join command for a new node; the node joins group_id when it connects. */
export function useCreateNode() {
  return useWrite(
    (body: { name: string; group_id: string }) =>
      api<JoinCommand>('/api/nodes', { method: 'POST', ...json(body) }),
    [NODES, OVERVIEW],
  );
}

/** Moves a joined node to another group. */
export function useMoveNode() {
  return useWrite(
    ({ id, group_id }: { id: string; group_id: string }) =>
      api<JoinedNode>(`/api/nodes/${encodeURIComponent(id)}`, {
        method: 'PATCH',
        ...json({ group_id }),
      }),
    [NODES, GROUPS],
  );
}

/** A new join command for a waiting node, handed to `issued`; the one given out before stops working. */
export function useNewJoinCommand(issued: (command: JoinCommand) => void) {
  return useWrite(
    (id: string) =>
      api<JoinCommand>(`/api/nodes/${encodeURIComponent(id)}/join-command`, { method: 'POST' }),
    [NODES],
    issued,
  );
}

export function useDeleteNode() {
  return useWrite(
    (id: string) => api<void>(`/api/nodes/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    [NODES, OVERVIEW, GROUPS],
  );
}

export function useCreateGroup() {
  return useWrite(
    (name: string) => api<Group>('/api/groups', { method: 'POST', ...json({ name }) }),
    [GROUPS],
  );
}

export function useRenameGroup() {
  return useWrite(
    ({ id, name }: { id: string; name: string }) =>
      api<Group>(`/api/groups/${encodeURIComponent(id)}`, { method: 'PATCH', ...json({ name }) }),
    [GROUPS],
  );
}

/** Only an empty group that is not the default can go; the server refuses the rest. */
export function useDeleteGroup() {
  return useWrite(
    (id: string) => api<void>(`/api/groups/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    [GROUPS],
  );
}

export function useSetDefaults() {
  return useWrite(
    (body: Defaults) => api<Defaults>('/api/defaults', { method: 'PUT', ...json(body) }),
    [DEFAULTS],
  );
}

/**
 * Forgets one of the user's devices. Its row leaves the list as soon as the
 * server agrees; the refetch that follows also updates the user's count.
 */
export function useRemoveDevice(userId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (deviceId: string) =>
      api<void>(
        `/api/users/${encodeURIComponent(userId)}/devices/${encodeURIComponent(deviceId)}`,
        { method: 'DELETE' },
      ),
    onSuccess: (_, deviceId) => {
      client.setQueryData<Device[]>(devicesKey(userId), (list) =>
        list?.filter((d) => d.id !== deviceId),
      );
      return client.invalidateQueries({ queryKey: USERS });
    },
  });
}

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
