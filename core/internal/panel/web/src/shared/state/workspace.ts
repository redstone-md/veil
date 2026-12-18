import type { QueryClient } from '@tanstack/react-query';
import { create } from 'zustand';
import { persist } from 'zustand/middleware';

import { KEYS } from '@/shared/api/keys';

type WorkspaceFilter = {
  /** The workspace the console's lists narrow to; "" shows every workspace. */
  workspace: string;
  setWorkspace: (workspace: string) => void;
};

/**
 * The console's workspace filter, kept in local storage so a reload stays
 * in the same workspace. The API client reads it on every request; each
 * /api/me answer checks it first (keepUsableWorkspace).
 */
export const useWorkspaceFilter = create<WorkspaceFilter>()(
  persist(
    (set) => ({
      workspace: '',
      setWorkspace: (workspace) => set({ workspace }),
    }),
    { name: 'veil.workspace' },
  ),
);

/**
 * The filter that holds for an admin who sees these workspaces: the stored
 * one while it is one of several they see, otherwise none. A deleted
 * workspace, or another admin's choice on this browser, would empty every list.
 */
export function usableWorkspace(stored: string, visible: readonly { id: string }[]): string {
  return visible.length > 1 && visible.some((w) => w.id === stored) ? stored : '';
}

/** Sets the filter and drops every answer read under the old one; /api/me does not depend on it. */
export function applyWorkspace(client: QueryClient, workspace: string) {
  useWorkspaceFilter.getState().setWorkspace(workspace);
  void client.resetQueries({ predicate: (q) => q.queryKey[0] !== KEYS.me[0] });
}

/** Drops a stored filter the admin can no longer use, as /api/me says what they see. */
export function keepUsableWorkspace(client: QueryClient, visible: readonly { id: string }[]) {
  const stored = useWorkspaceFilter.getState().workspace;
  const usable = usableWorkspace(stored, visible);
  if (usable !== stored) applyWorkspace(client, usable);
}
