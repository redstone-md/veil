import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, json, LOGIN_PATH } from '@/shared/api/client';
import type { Credentials, LoginAnswer, SignInMethods } from '@/shared/api/types';
import { useUi } from '@/shared/state/ui';

import { signInWithPasskey } from './passkey';

// The sign-in forms show their own errors.
const SIGN_IN_META = { inline: true };

/** Opens the console once a sign-in step ends with a session. */
function useSignedIn() {
  const client = useQueryClient();
  return async () => {
    await client.invalidateQueries();
    useUi.getState().setSignedIn(true);
  };
}

/** The password step; a "2fa" answer leaves the operator on the login page for the second step. */
export function useLogin() {
  const signedIn = useSignedIn();
  return useMutation({
    mutationFn: (credentials: Credentials) =>
      api<LoginAnswer>(LOGIN_PATH, { method: 'POST', ...json(credentials) }),
    meta: SIGN_IN_META,
    onSuccess: async (answer) => {
      if (answer?.next !== '2fa') await signedIn();
    },
  });
}

/** The second step with an authenticator app or recovery code. */
export function useSecondFactor() {
  const signedIn = useSignedIn();
  return useMutation({
    mutationFn: (code: string) => api<void>('/api/auth/2fa', { method: 'POST', ...json({ code }) }),
    meta: SIGN_IN_META,
    onSuccess: signedIn,
  });
}

/** A passkey sign-in, on its own or as the second step. */
export function usePasskeySignIn() {
  const signedIn = useSignedIn();
  return useMutation({ mutationFn: signInWithPasskey, meta: SIGN_IN_META, onSuccess: signedIn });
}

/** Leaves for the OIDC provider, which sends the browser back to the panel. */
export function useOidcSignIn() {
  return useMutation({
    mutationFn: () => api<{ url: string }>('/api/auth/oidc/start', { method: 'POST', ...json({}) }),
    meta: SIGN_IN_META,
    onSuccess: ({ url }) => window.location.assign(url),
  });
}

/** Which sign-in methods the panel offers; public. */
export function useSignInMethods() {
  return useQuery({
    queryKey: ['auth-methods'],
    queryFn: () => api<SignInMethods>('/api/auth/methods'),
    staleTime: Infinity,
  });
}

/** Signs out; the query client forgets the session's data as the console closes. */
export function useLogout() {
  return useMutation({
    mutationFn: () => api<void>('/api/logout', { method: 'POST' }),
    onSuccess: () => useUi.getState().setSignedIn(false),
  });
}
