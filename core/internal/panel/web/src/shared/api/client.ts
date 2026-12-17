import { toast } from 'sonner';

import { useUi } from '@/shared/state/ui';
import { useWorkspaceFilter } from '@/shared/state/workspace';

import { SIGN_IN_REASONS } from './signin-reasons';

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
  ['forbidden', 'Your role does not allow this. Ask an owner or an admin.'],
  [
    'bad_username',
    'Usernames are up to 64 letters, digits and . _ @ -, starting with a letter or digit.',
  ],
  ['bad_password', 'The password needs at least 8 characters.'],
  ['bad_role', 'Unknown role.'],
  ['self', 'You cannot change your own role, sign-in or account here.'],
  ['last_owner', 'The panel needs an owner. Make someone else an owner first.'],
  ['duplicate_admin', 'An admin with this username already exists.'],
  ['wrong_password', 'The current password is wrong.'],
  ['bad_token_name', 'The token needs a name of up to 64 characters.'],
  ['bad_scopes', 'Choose a role or at least one permission a token may hold.'],
  ['scope_exceeds_role', 'A token cannot do more than your own role allows.'],
  ['bad_token_expiry', 'The expiry must be in the future.'],
  ['bad_retention', 'That retention is out of range. Each field lists the days it allows.'],
  ['bad_channel_name', 'The name needs 1 to 64 characters.'],
  ['bad_webhook_url', 'The URL must be a full https:// address.'],
  ['webhook_url_not_https', 'Webhooks must use https://.'],
  ['webhook_url_private', 'That address is on a private network. Only an owner can allow that.'],
  ['bad_chat_ids', 'Add 1 to 10 chats: numeric IDs or @channel names, each once.'],
  ['bad_bot_token', 'That is not a bot token. BotFather gives one like 123456:ABC…'],
  ['bad_events', 'Unknown event type.'],
  ['bad_channel_kind', 'Unknown channel kind.'],
  ['channel_has_no_secret', 'Telegram channels have no signing secret.'],
  ['bad_notification_setting', 'That value is out of range. Each field lists what it allows.'],
  ['owner_only', 'Only an owner can let a webhook reach private networks or change its address.'],
  ['workspace_user_limit', 'This workspace has reached its user limit.'],
  ['workspace_traffic_limit', 'This workspace has used its traffic for the month.'],
  ['workspace_device_limit', "The device limit is above this workspace's cap."],
  ['workspace_group_limit', 'This workspace has reached its group limit.'],
  ['unknown_workspace', 'That workspace no longer exists.'],
  ['workspace_required', 'Choose a workspace.'],
  ['bad_grant', 'Give the admin a panel-wide role or roles in workspaces, each workspace once.'],
  ['bad_workspace_name', 'The workspace name needs 1 to 64 characters.'],
  ['duplicate_workspace', 'A workspace with this name already exists.'],
  ['bad_workspace_quota', 'Limits cannot be negative.'],
  [
    'workspace_not_empty',
    'Only an empty workspace can be deleted. Remove its users, groups and admins first.',
  ],
  ['default_workspace', 'The Default workspace cannot be deleted.'],
  ['invalid_country', 'Choose a country from the list.'],
  ['invalid_currency', 'The currency must be a three-letter ISO 4217 code, such as EUR.'],
  ['invalid_multiplier', 'The multiplier must be between 0.1 and 10.'],
  ['invalid_day', 'Days of the month must be between 1 and 28.'],
  ['invalid_traffic', 'The cap must be above zero and the alert between 1 and 100 %.'],
  ['invalid_cost', 'The cost cannot be negative and needs a currency.'],
  ['text_too_long', 'Region and provider take up to 64 characters, notes up to 2000.'],
  ['bad_backup_setting', 'Back up every 1 to 720 hours and keep 1 to 365 snapshots.'],
  ['backups_unavailable', 'This panel stores its data in PostgreSQL. Back it up with pg_dump.'],
  ['low_disk_space', 'The backup directory is short of free space. Free some, then try again.'],
  ...SIGN_IN_REASONS,
]);

/** The toast that says a request was outside the admin's role; one at a time. */
const FORBIDDEN_TOAST = 'forbidden';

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
  if (res.status === 401 && path !== LOGIN_PATH) {
    useUi.getState().setSignedIn(false);
  }
  if (!res.ok) {
    const error = new ApiError(res.status, await errorMessage(res));
    // The console hides what the role cannot do, so a 403 means the role
    // changed under an open page; say so wherever the request came from.
    if (res.status === 403) toast.error(error.message, { id: FORBIDDEN_TOAST });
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
