import { useQuery } from '@tanstack/react-query';

import { addPasskey } from '@/domains/auth/passkey';
import { api, json } from '@/shared/api/client';
import { KEYS } from '@/shared/api/keys';
import type { MySignIn, RecoveryCodes, SignInSettings, TotpSetup } from '@/shared/api/types';
import { useWrite, type WriteOptions } from '@/shared/api/use-write';

const post = <T>(path: string, body: unknown = {}) =>
  api<T>(path, { method: 'POST', ...json(body) });

// Finishing an enrollment turns the session into a full one, so /api/me changes too.
const MINE = [KEYS.signIn, KEYS.me] as const;

/** The signed-in admin's own sign-in methods. */
export function useMySignIn() {
  return useQuery({ queryKey: KEYS.signIn, queryFn: () => api<MySignIn>('/api/me/2fa') });
}

/** A new authenticator app secret; it only counts once a code confirms it. */
export function useStartTotp(options?: WriteOptions) {
  return useWrite(() => post<TotpSetup>('/api/me/2fa/totp'), [], options);
}

/**
 * Leaves /api/me alone: an enrollment session that this turns into a full
 * one would swap the page before the recovery codes are read. The dialog
 * refreshes it when it closes.
 */
export function useConfirmTotp(options?: WriteOptions) {
  return useWrite(
    (code: string) => post<RecoveryCodes>('/api/me/2fa/totp/confirm', { code }),
    [KEYS.signIn],
    options,
  );
}

export function useDisableTotp(options?: WriteOptions) {
  return useWrite(
    (body: { password: string; code: string }) => post<void>('/api/me/2fa/totp/disable', body),
    MINE,
    options,
  );
}

export function useRenewRecoveryCodes(options?: WriteOptions) {
  return useWrite(
    (code: string) => post<RecoveryCodes>('/api/me/2fa/recovery-codes', { code }),
    MINE,
    options,
  );
}

export function useAddPasskey(options?: WriteOptions) {
  return useWrite((name: string) => addPasskey(name), MINE, options);
}

export function useRemovePasskey() {
  return useWrite(
    (id: string) => api<void>(`/api/me/passkeys/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    MINE,
  );
}

/** Leaves for the OIDC provider; the callback links the account and returns to /account. */
export function useLinkOidc(options?: WriteOptions) {
  return useWrite(() => post<{ url: string }>('/api/me/oidc/link'), [], {
    ...options,
    done: ({ url }) => window.location.assign(url),
  });
}

export function useUnlinkOidc() {
  return useWrite(
    (id: string) => api<void>(`/api/me/oidc/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    MINE,
  );
}

/** The panel's sign-in settings; owners only. */
export function useSignInSettings(enabled = true) {
  return useQuery({
    queryKey: KEYS.signInSettings,
    queryFn: () => api<SignInSettings>('/api/auth/settings'),
    enabled,
  });
}

export function useSaveSignInSettings(options?: WriteOptions) {
  return useWrite(
    (body: SignInSettings) =>
      api<SignInSettings>('/api/auth/settings', { method: 'PUT', ...json(body) }),
    [KEYS.signInSettings, KEYS.signIn, ['auth-methods']],
    options,
  );
}

/** Changes the signed-in admin's password; their other sessions end. */
export function useChangeOwnPassword(options?: WriteOptions) {
  return useWrite(
    (body: { current_password: string; new_password: string }) =>
      post<void>('/api/me/password', body),
    [],
    options,
  );
}
