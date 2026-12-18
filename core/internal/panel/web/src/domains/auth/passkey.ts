import { i18n } from '@/shared/i18n';
import type {
  AuthenticationResponseJSON,
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
  RegistrationResponseJSON,
} from '@simplewebauthn/browser';

import { api, json } from '@/shared/api/client';
import type { Passkey } from '@/shared/api/types';

/** The browser's errors in the panel's words; the WebAuthn names are the stable part. */
const BROWSER_ERRORS = {
  NotAllowedError: 'auth:passkeyError.closed',
  InvalidStateError: 'auth:passkeyError.exists',
  SecurityError: 'auth:passkeyError.insecure',
} as const;

function browserError(name: string): string {
  const key = Object.entries(BROWSER_ERRORS).find(([known]) => known === name)?.[1];
  return i18n.t(key ?? 'auth:passkeyError.other');
}

/** What a ceremony's begin step answers: its handle and the options for the browser. */
type Started<Options> = { ceremony: string; options: { publicKey: Options } };

/**
 * Runs a ceremony: `begin` stores its challenge on the server and returns
 * the browser options, the browser asks the authenticator, and `finish`
 * receives the ceremony handle and the authenticator's answer.
 */
async function ceremony<Options, Credential, Result>(
  begin: string,
  finish: string,
  ask: (options: Options) => Promise<Credential>,
  extra: Record<string, unknown> = {},
): Promise<Result> {
  const started = await api<Started<Options>>(begin, { method: 'POST', ...json({}) });
  const credential = await ask(started.options.publicKey).catch((error: unknown) => {
    const name = error instanceof Error ? error.name : '';
    throw new Error(browserError(name), { cause: error });
  });
  return api<Result>(finish, {
    method: 'POST',
    ...json({ ceremony: started.ceremony, credential, ...extra }),
  });
}

/** Signs in with a passkey: alone, or as the second step when the password step cookie is set. */
export function signInWithPasskey(): Promise<void> {
  return ceremony(
    '/api/auth/passkey/begin',
    '/api/auth/passkey',
    async (
      optionsJSON: PublicKeyCredentialRequestOptionsJSON,
    ): Promise<AuthenticationResponseJSON> => {
      // Loaded on use: most sign-ins never touch a passkey.
      const { startAuthentication } = await import('@simplewebauthn/browser');
      return startAuthentication({ optionsJSON });
    },
  );
}

/** Creates a passkey on this device and adds it to the signed-in admin under `name`. */
export function addPasskey(name: string): Promise<Passkey> {
  return ceremony(
    '/api/me/passkeys/begin',
    '/api/me/passkeys',
    async (
      optionsJSON: PublicKeyCredentialCreationOptionsJSON,
    ): Promise<RegistrationResponseJSON> => {
      const { startRegistration } = await import('@simplewebauthn/browser');
      return startRegistration({ optionsJSON });
    },
    { name },
  );
}
