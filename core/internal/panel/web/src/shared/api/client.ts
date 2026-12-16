import { useUi } from '@/shared/state/ui';

/** The panel's words for the error codes the API answers with; other errors come as text. */
const REASONS = new Map([
  [
    'group_not_empty',
    'Only an empty group can be deleted. Move its nodes and users to other groups first.',
  ],
  ['default_group', 'New users join this group. Choose another group for new users first.'],
  ['unknown_group', 'That group no longer exists.'],
  ['group_required', 'Choose a group.'],
  ['bad_limit', 'The device limit cannot be negative.'],
  ['bad_quota', 'The traffic limit cannot be negative.'],
  ['bad_note', 'The note is longer than 2000 characters.'],
  ['bad_tags', 'Tags are 1 to 32 characters each, at most 10 per user.'],
  ['bad_reset_strategy', 'Unknown traffic reset.'],
  ['bad_on_hold', 'Days after the first connection must be between 1 and 3650.'],
  ['on_hold_with_expiry', 'Choose an expiry date or days after the first connection, not both.'],
  ['name_required', 'The name is missing.'],
  ['duplicate_name', 'A user with this name already exists.'],
  ['bad_expires_at', 'The expiry is not an RFC 3339 time.'],
  ['bad_cell', 'A number or list in this row cannot be read.'],
  ['no_nodes', "This user's groups have no nodes yet."],
]);

/** The panel's words for an API error code; an unknown code is returned as it is. */
export function reason(code: string): string {
  return REASONS.get(code) ?? code;
}

/**
 * A non-2xx answer: the HTTP status plus the server's `{error}` text when it
 * sent one, in the panel's words when it is one of the codes above.
 */
export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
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

async function errorMessage(res: Response): Promise<string> {
  const fallback = `Request failed (${res.status})`;
  try {
    const body: unknown = await res.json();
    if (typeof body === 'object' && body !== null && 'error' in body) {
      return typeof body.error === 'string' ? (REASONS.get(body.error) ?? body.error) : fallback;
    }
  } catch {
    // Empty or non-JSON body.
  }
  return fallback;
}

/**
 * Calls the panel API on the same origin. Writes always declare
 * application/json (the server answers 415 otherwise, even with no body). A
 * 401 (other than the login call's own) signs the operator out; any other non-2xx throws an ApiError.
 */
export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (!SAFE_METHODS.has((init.method ?? 'GET').toUpperCase())) {
    headers.set('Content-Type', 'application/json');
  }
  const res = await fetch(path, { ...init, headers, credentials: 'same-origin' });
  if (res.status === 401 && path !== LOGIN_PATH) {
    useUi.getState().setSignedIn(false);
  }
  if (!res.ok) {
    throw new ApiError(res.status, await errorMessage(res));
  }
  if (res.status === 204) {
    return undefined as T;
  }
  // The one trusted boundary: callers name the shape the endpoint returns.
  return (await res.json()) as T;
}

/** A JSON request body. */
export function json(body: unknown): Pick<RequestInit, 'body'> {
  return { body: JSON.stringify(body) };
}
