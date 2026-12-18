import { toast } from 'sonner';

import { i18n, tKey } from '@/shared/i18n';
import { useUi } from '@/shared/state/ui';
import { useWorkspaceFilter } from '@/shared/state/workspace';

/** An error code the API answers with, as opposed to free text. */
const CODE = /^[a-z0-9_]+$/;

/** The toast that says a request was outside the admin's role; one at a time. */
const FORBIDDEN_TOAST = 'forbidden';

/** The panel's words for an API error code (the `errors` namespace), when it has some. */
function words(code: string): string | undefined {
  const key = `errors:${code}`;
  return CODE.test(code) && i18n.exists(key) ? tKey(key) : undefined;
}

/** The panel's words for an API error code; an unknown code, or free text, is returned as it is. */
export function wordsOrCode(code: string): string {
  return words(code) ?? code;
}

/**
 * The panel's words for a refusal the server named by code alone, such as a
 * bulk item's: a code this console does not know yet gets a generic sentence
 * naming it, so a refusal never reads as a bare code.
 */
export function wordsOrGeneric(code: string): string {
  return words(code) ?? (CODE.test(code) ? i18n.t('errors:unknownCode', { code }) : code);
}

/**
 * A non-2xx answer: the HTTP status plus the server's `{code}` or `{error}`,
 * in the panel's words when it is one of the codes above.
 */
export class ApiError extends Error {
  readonly status: number;
  /** The error code the server named, for callers that answer one refusal differently. */
  readonly code: string | undefined;
  /** The client already told the operator (a 403 toast, a sign-out), so nothing repeats it. */
  readonly reported: boolean;

  constructor(status: number, message: string, reported = false, code?: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.reported = reported;
  }
}

/**
 * The server refused the request (4xx): asking again gets the same answer, so
 * queries do not retry it. A 401 has already signed the operator out.
 */
export function isRefusal(error: Error): boolean {
  return error instanceof ApiError && error.status >= 400 && error.status < 500;
}

// A 401 from the login call is a credential error for the form, not an expired session.
export const LOGIN_PATH = '/api/login';
const SAFE_METHODS = new Set(['GET', 'HEAD']);

/** A non-2xx answer's words and, when it names one, its code. */
type ErrorDescription = { message: string; code?: string };

/** Reads a non-2xx answer's body into the words and code an ApiError carries. */
async function describeError(res: Response): Promise<ErrorDescription> {
  const fallback = { message: i18n.t('errors:requestFailed', { status: res.status }) };
  try {
    const body: unknown = await res.json();
    if (typeof body === 'object' && body !== null) {
      // Some refusals name a code beside an English sentence for API users.
      const code = 'code' in body && typeof body.code === 'string' ? body.code : undefined;
      const known = code === undefined ? undefined : words(code);
      if (known) return { message: known, code };
      if ('error' in body && typeof body.error === 'string') {
        const { error } = body;
        return { message: wordsOrCode(error), code: CODE.test(error) ? error : code };
      }
    }
  } catch {
    // Empty or non-JSON body.
  }
  return fallback;
}

/**
 * Calls the panel API on the same origin. Writes always declare
 * application/json (the server answers 415 otherwise, even with no body). A
 * 401 (other than the login call's own) signs the operator out; a 403 is
 * toasted; any non-2xx throws an ApiError.
 */
export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  const read = SAFE_METHODS.has((init.method ?? 'GET').toUpperCase());
  if (!read) {
    headers.set('Content-Type', 'application/json');
  }
  const url = read ? withWorkspace(path) : path;
  const res = await fetch(url, { ...init, headers, credentials: 'same-origin' });
  const expired = res.status === 401 && path !== LOGIN_PATH;
  if (expired) {
    useUi.getState().setSignedIn(false);
  }
  if (!res.ok) {
    // The console hides what the role cannot do, so a 403 means the role
    // changed under an open page; say so wherever the request came from.
    const forbidden = res.status === 403;
    const { message, code } = await describeError(res);
    const error = new ApiError(res.status, message, expired || forbidden, code);
    if (forbidden) toast.error(error.message, { id: FORBIDDEN_TOAST });
    throw error;
  }
  if (res.status === 204) {
    return undefined as T;
  }
  // The one trusted boundary: callers name the shape the endpoint returns.
  return (await res.json()) as T;
}

/**
 * Adds the console's workspace filter to a read. Lists narrow to it and
 * other endpoints ignore it, so the filter lives here once instead of in
 * every query.
 */
export function withWorkspace(path: string): string {
  const ws = useWorkspaceFilter.getState().workspace;
  if (!ws) return path;
  return `${path}${path.includes('?') ? '&' : '?'}workspace=${encodeURIComponent(ws)}`;
}

/** A JSON request body. */
export function json(body: unknown): Pick<RequestInit, 'body'> {
  return { body: JSON.stringify(body) };
}
