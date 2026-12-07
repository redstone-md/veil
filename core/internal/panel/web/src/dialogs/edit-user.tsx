import { useState } from 'preact/hooks';

import { usePatchUser, useResetKey } from '../api/queries';
import type { PatchUserBody, User } from '../api/types';
import { DialogError, DialogTitle } from '../components/dialog';
import { PendingLabel } from '../components/pending-label';
import { quotaLevel } from '../components/usage-bar';
import { useClock } from '../lib/clock';
import { formatBytes, monthName } from '../lib/format';
import { useUi } from '../state/ui';
import {
  type ExpiryDraft,
  ExpiryField,
  expiryDraft,
  expiryTime,
  type QuotaDraft,
  QuotaField,
  quotaDraft,
  quotaBytes,
} from './limit-fields';

const HINT_TONE = { near: 'warn', full: 'bad' } as const;

type Draft = { active: boolean; quota: QuotaDraft; expiry: ExpiryDraft };

const draftOf = (user: User): Draft => ({
  active: user.status !== 'revoked',
  quota: quotaDraft(user.quota_bytes),
  expiry: expiryDraft(user.expires_at),
});

/**
 * Only what the operator changed from user, the user the draft started from,
 * so Save never rewrites the rest: an untouched expiry keeps its exact time,
 * an expired user keeps their status. Undefined while a field does not parse.
 */
function changes(user: User, draft: Draft): PatchUserBody | undefined {
  const bytes = quotaBytes(draft.quota);
  const expires = expiryTime(draft.expiry);
  if (bytes === undefined || expires === undefined) return undefined;
  const before = draftOf(user);
  const body: PatchUserBody = {};
  if (draft.active !== before.active) body.status = draft.active ? 'active' : 'revoked';
  if (bytes === null && user.quota_bytes !== undefined) body.clear_quota = true;
  if (bytes !== null && bytes !== user.quota_bytes) body.quota_bytes = bytes;
  if (expires === null && user.expires_at !== undefined) body.clear_expiry = true;
  if (expires !== null && draft.expiry.day !== before.expiry.day) body.expires_at = expires;
  return body;
}

/** "97.0 GB used so far in December", amber or red once that is near the limit being typed. */
function UsedHint({ used, quota }: { used: number; quota: number | null | undefined }) {
  const month = useClock(monthName);
  const level = quota ? quotaLevel(used, quota) : undefined;
  return (
    <p class={level ? `hint ${HINT_TONE[level]}` : 'hint'}>
      {formatBytes(used)} used so far in {month}
    </p>
  );
}

/** Edit: access, quota and expiry, plus the "Reset key" action, which asks first. */
export function EditUser({ user }: { user: User }) {
  const patch = usePatchUser();
  const openDialog = useUi((s) => s.openDialog);
  const closeDialog = useUi((s) => s.closeDialog);
  // The user as the dialog opened. The draft starts from it and Save sends only
  // what differs from it, so later polls neither overwrite what the operator
  // typed nor get undone by it (another admin's revoke stays).
  const [opened] = useState(user);
  const [draft, setDraft] = useState(() => draftOf(opened));

  const submit = (event: SubmitEvent) => {
    event.preventDefault();
    const body = changes(opened, draft);
    if (body === undefined) return;
    if (Object.keys(body).length === 0) {
      closeDialog();
      return;
    }
    patch.mutate({ id: user.id, ...body }, { onSuccess: closeDialog });
  };

  return (
    <form onSubmit={submit}>
      <DialogTitle>Edit {user.name}</DialogTitle>
      <fieldset>
        <legend>Access</legend>
        <div class="seg">
          {[true, false].map((active) => (
            <label key={String(active)}>
              <input
                type="radio"
                name="access"
                checked={draft.active === active}
                onChange={() => setDraft({ ...draft, active })}
              />
              <span>{active ? 'Active' : 'Disabled'}</span>
            </label>
          ))}
        </div>
      </fieldset>
      <QuotaField
        value={draft.quota}
        onChange={(quota) => setDraft({ ...draft, quota })}
        hint={<UsedHint used={user.used_bytes} quota={quotaBytes(draft.quota)} />}
      />
      <ExpiryField value={draft.expiry} onChange={(expiry) => setDraft({ ...draft, expiry })} />
      <div class="danger-row">
        <div>
          <div class="danger-title">Reset key</div>
          <p class="hint">
            For a lost device. It disconnects every device of this user until they get a new link.
          </p>
        </div>
        <button
          class="btn danger"
          type="button"
          onClick={() => openDialog({ kind: 'reset-key', id: user.id })}
        >
          Reset key
        </button>
      </div>
      <DialogError error={patch.error} />
      <div class="dialog-foot">
        <button class="btn" type="button" onClick={closeDialog}>
          Cancel
        </button>
        <button class="btn primary" type="submit" disabled={patch.isPending}>
          <PendingLabel pending={patch.isPending} idle="Save" busy="Saving" />
        </button>
      </div>
    </form>
  );
}

/** The confirmation before a key reset. Cancel goes back to Edit; success offers the new link. */
export function ResetKey({ user }: { user: User }) {
  const reset = useResetKey();
  const openDialog = useUi((s) => s.openDialog);

  return (
    <>
      <DialogTitle>Reset the key for {user.name}?</DialogTitle>
      <p class="dialog-lead">
        This disconnects every device of this user from every node. They can connect again only with
        a new link.
      </p>
      <DialogError error={reset.error} />
      <div class="dialog-foot">
        <button
          class="btn"
          type="button"
          onClick={() => openDialog({ kind: 'edit-user', id: user.id })}
        >
          Cancel
        </button>
        <button
          class="btn destructive"
          type="button"
          disabled={reset.isPending}
          onClick={() =>
            reset.mutate(user.id, {
              onSuccess: () => openDialog({ kind: 'link', id: user.id }),
            })
          }
        >
          <PendingLabel pending={reset.isPending} idle="Reset key" busy="Resetting" />
        </button>
      </div>
    </>
  );
}
