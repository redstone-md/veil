import { useId, useState } from 'preact/hooks';

import { useGroupOptions, useSetDefaults } from '../api/queries';
import type { Defaults } from '../api/types';
import { DialogError, DialogTitle } from '../components/dialog';
import { PendingLabel } from '../components/pending-label';
import { Picker } from '../components/picker';
import { useUi } from '../state/ui';
import { DeviceLimitField, deviceLimit, deviceLimitDraft } from './limit-fields';

/** Edit defaults: the group new users join, and the device limit of users who follow the default. */
export function EditDefaults({ defaults }: { defaults: Defaults }) {
  const save = useSetDefaults();
  const closeDialog = useUi((s) => s.closeDialog);
  const groups = useGroupOptions().data ?? [];
  const groupId = useId();
  const [group, setGroup] = useState(defaults.group_id);
  const [devices, setDevices] = useState(() => deviceLimitDraft(defaults.device_limit));

  const submit = (event: SubmitEvent) => {
    event.preventDefault();
    const limit = deviceLimit(devices);
    // The browser has already flagged an unreadable count; the default has no "Default".
    if (limit === undefined || limit === null) return;
    if (group === defaults.group_id && limit === defaults.device_limit) {
      closeDialog();
      return;
    }
    save.mutate({ group_id: group, device_limit: limit }, { onSuccess: closeDialog });
  };

  return (
    <form onSubmit={submit}>
      <DialogTitle>Edit defaults</DialogTitle>
      <div class="field first">
        <label class="field-label strong" for={groupId}>
          Group for new users
        </label>
        <Picker id={groupId} value={group} options={groups} onPick={setGroup} required />
      </div>
      <DeviceLimitField value={devices} onChange={setDevices} />
      <DialogError error={save.error} />
      <div class="dialog-foot">
        <button class="btn" type="button" onClick={closeDialog}>
          Cancel
        </button>
        <button class="btn primary" type="submit" disabled={save.isPending}>
          <PendingLabel pending={save.isPending} idle="Save" busy="Saving" />
        </button>
      </div>
    </form>
  );
}
