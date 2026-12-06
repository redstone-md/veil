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

const joined = (nodes: Node[]) => nodes.filter(isJoined);

/** The nodes that have joined, for picking one to serve a link. */
export function useJoinedNodes() {
  return useQuery({ ...nodesQuery, select: joined });
}

const toNamePairs = (nodes: Node[]) => joined(nodes).map((n) => [n.id, n.name] as const);

/**
 * Joined node ID and name pairs from the nodes list. Structural sharing keeps
 * the same array while names are unchanged, so polls that only move rates or
 * poll times re-render nothing.
 */
export function useNodeNames() {
  return useQuery({ ...nodesQuery, select: toNamePairs });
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
 * The user's link for a node, or for the server's default node when nodeId is
 * omitted. Fetched once per dialog open and dropped from memory as soon as the
 * dialog closes, since the link carries the user's private key. A refusal
 * (409: no node can serve links) is the answer, not something to retry.
 */
export function useUserLink(id: string, nodeId?: string) {
  const query = nodeId ? `?node=${encodeURIComponent(nodeId)}` : '';
  return useQuery({
    queryKey: [...USERS, id, 'link', nodeId ?? 'default'],
    queryFn: () => api<UserLink>(`/api/users/${encodeURIComponent(id)}/link${query}`),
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
    [USERS, OVERVIEW],
  );
}

export function usePatchUser() {
  return useWrite(
    ({ id, ...body }: PatchUserBody & { id: string }) =>
      api<User>(`/api/users/${encodeURIComponent(id)}`, { method: 'PATCH', ...json(body) }),
    [USERS, OVERVIEW],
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
    [USERS, OVERVIEW],
  );
}

export function useCreateNode() {
  return useWrite(
    (name: string) => api<JoinCommand>('/api/nodes', { method: 'POST', ...json({ name }) }),
    [NODES, OVERVIEW],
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
    [NODES, OVERVIEW],
  );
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
