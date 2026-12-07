import { create } from 'zustand';

import type { JoinCommand, Node } from '../api/types';

/** A join command just issued for the node called name. The panel keeps only a hash, so this is its one showing. */
export type IssuedJoin = JoinCommand & { name: string };

export type Dialog =
  | { kind: 'add-user' }
  | { kind: 'edit-user'; id: string }
  | { kind: 'reset-key'; id: string }
  | { kind: 'link'; id: string }
  | { kind: 'delete-user'; id: string }
  /** Step 1 asks for a name; with `issued` it shows step 2, the command to run. */
  | { kind: 'add-node'; issued?: IssuedJoin }
  /** Carries the node, so the confirmation outlives its row. */
  | { kind: 'remove-node'; node: Node };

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
