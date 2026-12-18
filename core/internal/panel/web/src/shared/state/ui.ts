import { create } from 'zustand';

/** The panel-wide overlays; screen-level state stays in the screens. */
export type Overlay = 'palette' | 'add-user' | 'add-node' | null;

/**
 * Whether the app starts signed in. The panel serves the pages by the session:
 * signed out, every route but /login redirects there, and signed in, /login
 * redirects home. So the path the app loads at already says which.
 */
export function signedInAt(pathname: string): boolean {
  return pathname !== '/login';
}

type UiState = {
  /** Starts from the path; the first 401 from the API flips it to false and closes any overlay. */
  signedIn: boolean;
  overlay: Overlay;
  setSignedIn: (signedIn: boolean) => void;
  open: (overlay: Exclude<Overlay, null>) => void;
  close: () => void;
};

/** Read through selectors only: `useUi((s) => s.signedIn)`. */
export const useUi = create<UiState>()((set) => ({
  signedIn: signedInAt(location.pathname),
  overlay: null,
  setSignedIn: (signedIn) => set(signedIn ? { signedIn } : { signedIn, overlay: null }),
  open: (overlay) => set({ overlay }),
  close: () => set({ overlay: null }),
}));
