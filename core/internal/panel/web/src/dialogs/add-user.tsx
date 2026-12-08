import { useState } from 'preact/hooks';

import { useCreateUser, useDefaults } from '../api/queries';
import type { CreateUserBody } from '../api/types';
import { DialogError, DialogTitle } from '../components/dialog';
import { PendingLabel } from '../components/pending-label';
import { useUi } from '../state/ui';
import { GroupsField } from './groups-field';
import {
  DeviceLimitField,
  deviceLimit,
  deviceLimitDraft,
  ExpiryField,
  expiryDraft,
  expiryTime,
  QuotaField,
  quotaDraft,
  quotaBytes,
} from './limit-fields';

/**
 * Add user: a name, groups, and optional limits. Success opens the new
 * user's link. Untouched groups and device limit are left to the server,
 * which applies the panel defaults the form shows. A user with no group
 * joins the default one, so unchecking the last group leaves it checked.
 */
export function AddUser() {
  const create = useCreateUser();
  const defaults = useDefaults().data;
  const openDialog = useUi((s) => s.openDialog);
  const closeDialog = useUi((s) => s.closeDialog);
  const [name, setName] = useState('');
  // Empty until the operator picks some: the default group, once it has loaded.
  const [groups, setGroups] = useState<string[]>([]);
  const [quota, setQuota] = useState(quotaDraft);
  const [expiry, setExpiry] = useState(expiryDraft);
  const [devices, setDevices] = useState(() => deviceLimitDraft(null));
  const fallbackGroups = defaults ? [defaults.group_id] : [];
  const shownGroups = groups.length > 0 ? groups : fallbackGroups;

  const submit = (event: SubmitEvent) => {
    event.preventDefault();
    const bytes = quotaBytes(quota);
    const expires = expiryTime(expiry);
    const limit = deviceLimit(devices);
    // The browser has already flagged an unreadable figure or a missing day.
    if (name.trim() === '' || bytes === undefined || expires === undefined) return;
    if (limit === undefined) return;
    const body: CreateUserBody = { name: name.trim() };
    if (groups.length > 0) body.groups = groups;
    if (bytes !== null) body.quota_bytes = bytes;
    if (expires !== null) body.expires_at = expires;
    if (limit !== null) body.device_limit = limit;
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
      <GroupsField value={shownGroups} onChange={setGroups} />
      <QuotaField value={quota} onChange={setQuota} />
      <DeviceLimitField
        value={devices}
        onChange={setDevices}
        offerDefault
        fallback={defaults?.device_limit}
      />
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
