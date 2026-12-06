import { create } from 'zustand';

export type Dialog =
  | { kind: 'add-user' }
  | { kind: 'edit-user'; id: string }
  | { kind: 'reset-key'; id: string }
  | { kind: 'link'; id: string }
  | { kind: 'delete-user'; id: string }
  | { kind: 'add-node' };

type UiState = {
  /** Optimistic: the first 401 from the API flips it to false (and closes any dialog). */
  signedIn: boolean;
  filter: string;
  dialog: Dialog | null;
  setSignedIn: (signedIn: boolean) => void;
  setFilter: (filter: string) => void;
  openDialog: (dialog: Dialog) => void;
  closeDialog: () => void;
};

/** Read through selectors only: `useUi((s) => s.signedIn)`. */
export const useUi = create<UiState>()((set) => ({
  signedIn: true,
  filter: '',
  dialog: null,
  setSignedIn: (signedIn) => set(signedIn ? { signedIn } : { signedIn, dialog: null }),
  setFilter: (filter) => set({ filter }),
  openDialog: (dialog) => set({ dialog }),
  closeDialog: () => set({ dialog: null }),
}));
