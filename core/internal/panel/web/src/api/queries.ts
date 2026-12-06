import { type QueryKey, useMutation, useQuery, useQueryClient } from '@tanstack/preact-query';

import { useUi } from '../state/ui';
import { api, json, LOGIN_PATH } from './client';
import type {
  CreateUserBody,
  Credentials,
  NewNode,
  Node,
  Overview,
  PatchUserBody,
  User,
  UserLink,
} from './types';

const OVERVIEW: QueryKey = ['overview'];
const USERS: QueryKey = ['users'];
const NODES: QueryKey = ['nodes'];

const OVERVIEW_POLL_MS = 5_000;
const LIST_POLL_MS = 10_000;

export function useOverview() {
  return useQuery({
    queryKey: OVERVIEW,
    queryFn: () => api<Overview>('/api/overview'),
    refetchInterval: OVERVIEW_POLL_MS,
  });
}

export function useUsers() {
  return useQuery({
    queryKey: USERS,
    queryFn: () => api<User[]>('/api/users'),
    refetchInterval: LIST_POLL_MS,
  });
}

export function useNodes() {
  return useQuery({
    queryKey: NODES,
    queryFn: () => api<Node[]>('/api/nodes'),
    refetchInterval: LIST_POLL_MS,
  });
}

/** The user's link for a node, or for the first online node when nodeId is omitted. Fetched once per dialog open. */
export function useUserLink(id: string, nodeId?: string) {
  const query = nodeId ? `?node=${encodeURIComponent(nodeId)}` : '';
  return useQuery({
    queryKey: [...USERS, id, 'link', nodeId ?? 'default'],
    queryFn: () => api<UserLink>(`/api/users/${encodeURIComponent(id)}/link${query}`),
    staleTime: Infinity,
  });
}

/** A mutation that refreshes the given queries once it succeeds. */
function useWrite<TVars, TData>(
  write: (vars: TVars) => Promise<TData>,
  invalidates: readonly QueryKey[],
) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: write,
    onSuccess: () =>
      Promise.all(invalidates.map((queryKey) => client.invalidateQueries({ queryKey }))),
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
    (name: string) => api<NewNode>('/api/nodes', { method: 'POST', ...json({ name }) }),
    [NODES, OVERVIEW],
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
