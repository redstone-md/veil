import { useQuery, useQueryClient } from '@tanstack/react-query';

import { api, json } from '@/shared/api/client';
import { KEYS, LIST_POLL_MS } from '@/shared/api/keys';
import type {
  Admin,
  ApiToken,
  CreateAdminBody,
  CreateTokenBody,
  Me,
  PasswordAnswer,
  Permission,
  Role,
  RoleMatrix,
  TokenCreated,
  WorkspaceGrant,
} from '@/shared/api/types';
import { useWrite, type WriteOptions } from '@/shared/api/use-write';
import { keepUsableWorkspace } from '@/shared/state/workspace';

const adminPath = (username: string) => `/api/admins/${encodeURIComponent(username)}`;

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

/** The built-in roles and what each grants, as the API enforces them. */
export function useRoles() {
  return useQuery({
    queryKey: KEYS.roles,
    queryFn: () => api<RoleMatrix>('/api/roles'),
    staleTime: Infinity,
  });
}

export function useAdmins(enabled = true) {
  return useQuery({
    queryKey: KEYS.admins,
    queryFn: () => api<Admin[]>('/api/admins'),
    refetchInterval: LIST_POLL_MS,
    enabled,
  });
}

export function useCreateAdmin(options?: WriteOptions) {
  return useWrite(
    (body: CreateAdminBody) =>
      api<PasswordAnswer>('/api/admins', { method: 'POST', ...json(body) }),
    [KEYS.admins],
    options,
  );
}

export function usePatchAdmin(options?: WriteOptions) {
  return useWrite(
    ({
      username,
      ...body
    }: {
      username: string;
      role?: Role;
      workspaces?: WorkspaceGrant[];
      disabled?: boolean;
    }) => api<Admin>(adminPath(username), { method: 'PATCH', ...json(body) }),
    [KEYS.admins],
    options,
  );
}

/** Sets a generated one-time password; the answer carries it once. */
export function useResetAdminPassword() {
  return useWrite(
    (username: string) =>
      api<PasswordAnswer>(`${adminPath(username)}/password`, { method: 'POST', ...json({}) }),
    [KEYS.admins],
  );
}

export function useDeleteAdmin() {
  return useWrite(
    (username: string) => api<void>(adminPath(username), { method: 'DELETE' }),
    [KEYS.admins, KEYS.tokens],
  );
}

export function useTokens(enabled = true) {
  return useQuery({
    queryKey: KEYS.tokens,
    queryFn: () => api<ApiToken[]>('/api/tokens'),
    refetchInterval: LIST_POLL_MS,
    enabled,
  });
}

export function useCreateToken(options?: WriteOptions) {
  return useWrite(
    (body: CreateTokenBody) => api<TokenCreated>('/api/tokens', { method: 'POST', ...json(body) }),
    [KEYS.tokens],
    options,
  );
}

export function useRevokeToken() {
  return useWrite(
    (id: string) => api<void>(`/api/tokens/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    [KEYS.tokens],
  );
}

/** Removes another admin's authenticator app and passkeys; owners only. */
export function useResetAdmin2fa() {
  return useWrite(
    (username: string) =>
      api<void>(`${adminPath(username)}/2fa/reset`, { method: 'POST', ...json({}) }),
    [KEYS.admins],
  );
}
