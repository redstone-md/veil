import { i18n } from '@/shared/i18n';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useCallback, useMemo } from 'react';

import { useMe } from '@/domains/access/api';
import { api, json } from '@/shared/api/client';
import { KEYS, LIST_POLL_MS } from '@/shared/api/keys';
import type { MeWorkspace, Workspace, WorkspaceQuota } from '@/shared/api/types';
import { useWrite, type WriteOptions } from '@/shared/api/use-write';
import { useWorkspaceFilter } from '@/shared/state/workspace';

const path = (id: string) => `/api/workspaces/${encodeURIComponent(id)}`;

/** The workspaces the caller works in, with their limits and this month's usage. */
export function useWorkspaces(enabled = true) {
  return useQuery({
    queryKey: KEYS.workspaces,
    queryFn: () => api<Workspace[]>('/api/workspaces'),
    refetchInterval: LIST_POLL_MS,
    enabled,
  });
}

// A new or removed workspace changes what /api/me lists, and so whether the
// console shows workspace controls at all.
const AFFECTED = [KEYS.workspaces, KEYS.me];

export function useCreateWorkspace(options?: WriteOptions) {
  return useWrite(
    (body: { name: string; quota: WorkspaceQuota }) =>
      api<Workspace>('/api/workspaces', { method: 'POST', ...json(body) }),
    AFFECTED,
    options,
  );
}

/** A quota replaces all four limits; null removes one. */
export function usePatchWorkspace(options?: WriteOptions) {
  return useWrite(
    ({ id, ...body }: { id: string; name?: string; quota?: WorkspaceQuota }) =>
      api<Workspace>(path(id), { method: 'PATCH', ...json(body) }),
    AFFECTED,
    options,
  );
}

/** Only an empty workspace other than Default can go; the server refuses the rest. */
export function useDeleteWorkspace() {
  return useWrite((id: string) => api<void>(path(id), { method: 'DELETE' }), AFFECTED);
}

/** The built-in workspace, which every install has. */
export const DEFAULT_WORKSPACE = 'default';

/** A workspace's name as shown: the built-in one's stock name follows the console's language. */
export function workspaceName(w: { id: string; name: string }): string {
  return w.id === DEFAULT_WORKSPACE && w.name === 'Default' ? i18n.t('workspaces:default') : w.name;
}

export type WorkspaceChrome = {
  /** Whether the console shows workspace controls: only with more than one workspace. */
  shown: boolean;
  workspaces: MeWorkspace[];
  /** The workspace the lists narrow to; "" for all of them. */
  current: string;
  /** A workspace's name, or its ID when the caller cannot see it. */
  nameOf: (id: string) => string;
  /** Whether lists mix workspaces and so need a Workspace column. */
  mixed: boolean;
};

/**
 * What the console needs to know about workspaces. Small installs have one
 * and see none of this; a stored filter for a workspace the caller no
 * longer sees counts as "all".
 */
export function useWorkspaceChrome(): WorkspaceChrome {
  const list = useMe().data?.workspaces;
  const stored = useWorkspaceFilter((s) => s.workspace);
  return useMemo(() => {
    const workspaces = (list ?? []).map((w) => ({ ...w, name: workspaceName(w) }));
    const shown = workspaces.length > 1;
    const current = shown && workspaces.some((w) => w.id === stored) ? stored : '';
    const names = new Map(workspaces.map((w) => [w.id, w.name]));
    return {
      shown,
      workspaces,
      current,
      nameOf: (id: string) => names.get(id) ?? id,
      mixed: shown && current === '',
    };
  }, [list, stored]);
}

/** Switches the console's workspace filter and refetches everything under it. */
export function useSwitchWorkspace(): (id: string) => void {
  const client = useQueryClient();
  const set = useWorkspaceFilter((s) => s.setWorkspace);
  return useCallback(
    (id) => {
      set(id);
      // /api/me does not depend on the filter; the rest drop their old answers.
      void client.resetQueries({ predicate: (q) => q.queryKey[0] !== KEYS.me[0] });
    },
    [client, set],
  );
}
