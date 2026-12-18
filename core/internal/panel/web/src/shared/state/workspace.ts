import { create } from 'zustand';
import { persist } from 'zustand/middleware';

type WorkspaceFilter = {
  /** The workspace the console's lists narrow to; "" shows every workspace. */
  workspace: string;
  setWorkspace: (workspace: string) => void;
};

/**
 * The console's workspace filter, kept in local storage so a reload stays
 * in the same workspace. The API client reads it on every request.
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
