import type {
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
} from '@simplewebauthn/browser';

import { api, json } from '@/shared/api/client';
import type { Ceremony } from '@/shared/api/types';

/** The browser's errors in the panel's words; the WebAuthn names are the stable part. */
const BROWSER_ERRORS: Record<string, string> = {
  NotAllowedError: 'The passkey prompt was closed or timed out.',
  InvalidStateError: 'That passkey is already added to your account.',
  SecurityError: 'The browser refused: passkeys need https:// or localhost.',
};

/**
 * Runs a ceremony: `begin` stores its challenge on the server and returns
 * the browser options, the browser asks the authenticator, and `finish`
 * receives the ceremony handle and the authenticator's answer.
 */
async function ceremony<T>(
  begin: string,
  finish: string,
  ask: (options: unknown) => Promise<unknown>,
  extra: Record<string, unknown> = {},
): Promise<T> {
  const started = await api<Ceremony>(begin, { method: 'POST', ...json({}) });
  let credential: unknown;
  try {
    credential = await ask(started.options.publicKey);
  } catch (error) {
    const name = error instanceof Error ? error.name : '';
    throw new Error(BROWSER_ERRORS[name] ?? 'The passkey could not be used.', { cause: error });
  }
  return api<T>(finish, {
    method: 'POST',
    ...json({ ceremony: started.ceremony, credential, ...extra }),
  });
}

/** Signs in with a passkey: alone, or as the second step when the password step cookie is set. */
export function signInWithPasskey(): Promise<void> {
  return ceremony('/api/auth/passkey/begin', '/api/auth/passkey', async (options) => {
    // Loaded on use: most sign-ins never touch a passkey.
    const { startAuthentication } = await import('@simplewebauthn/browser');
    return startAuthentication({ optionsJSON: options as PublicKeyCredentialRequestOptionsJSON });
  });
}

/** Creates a passkey on this device and adds it to the signed-in admin under `name`. */
export function addPasskey<T>(name: string): Promise<T> {
  return ceremony<T>(
    '/api/me/passkeys/begin',
    '/api/me/passkeys',
    async (options) => {
      const { startRegistration } = await import('@simplewebauthn/browser');
      return startRegistration({ optionsJSON: options as PublicKeyCredentialCreationOptionsJSON });
    },
    { name },
  );
}
