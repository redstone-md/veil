import { useState } from 'preact/hooks';

import { useCreateUser } from '../api/queries';
import type { CreateUserBody } from '../api/types';
import { DialogError, DialogTitle } from '../components/dialog';
import { PendingLabel } from '../components/pending-label';
import { useUi } from '../state/ui';
import {
  ExpiryField,
  expiryDraft,
  expiryTime,
  QuotaField,
  quotaDraft,
  quotaBytes,
} from './limit-fields';

/** Add user: a name, an optional quota and expiry. Success opens the new user's link. */
export function AddUser() {
  const create = useCreateUser();
  const openDialog = useUi((s) => s.openDialog);
  const closeDialog = useUi((s) => s.closeDialog);
  const [name, setName] = useState('');
  const [quota, setQuota] = useState(quotaDraft);
  const [expiry, setExpiry] = useState(expiryDraft);

  const submit = (event: SubmitEvent) => {
    event.preventDefault();
    const bytes = quotaBytes(quota);
    const expires = expiryTime(expiry);
    // The browser has already flagged an unreadable figure or a missing day.
    if (name.trim() === '' || bytes === undefined || expires === undefined) return;
    const body: CreateUserBody = { name: name.trim() };
    if (bytes !== null) body.quota_bytes = bytes;
    if (expires !== null) body.expires_at = expires;
    create.mutate(body, { onSuccess: (user) => openDialog({ kind: 'link', id: user.id }) });
  };

  return (
    <form onSubmit={submit}>
      <DialogTitle>Add user</DialogTitle>
      <label class="field first">
        <span class="field-label strong">Name</span>
        <input
          class="input"
          type="text"
          required
          // At least one character that is not a space: the name is sent trimmed.
          pattern=".*\S.*"
          autofocus
          autocomplete="off"
          value={name}
          onInput={(event) => setName(event.currentTarget.value)}
        />
      </label>
      <QuotaField value={quota} onChange={setQuota} />
      <ExpiryField value={expiry} onChange={setExpiry} />
      <DialogError error={create.error} />
      <div class="dialog-foot">
        <button class="btn" type="button" onClick={closeDialog}>
          Cancel
        </button>
        <button class="btn primary" type="submit" disabled={create.isPending}>
          <PendingLabel pending={create.isPending} idle="Add user" busy="Adding" />
        </button>
      </div>
    </form>
  );
}
