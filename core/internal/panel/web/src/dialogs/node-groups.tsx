import { useState } from 'preact/hooks';

import { useSetNodeGroups } from '../api/queries';
import type { JoinedNode } from '../api/types';
import { DialogError, DialogTitle } from '../components/dialog';
import { PendingLabel } from '../components/pending-label';
import { useUi } from '../state/ui';
import { GroupsField, sameGroups } from './groups-field';

/** A node's groups: it serves the users of each one checked, and needs one. */
export function NodeGroups({ node }: { node: JoinedNode }) {
  const save = useSetNodeGroups();
  const closeDialog = useUi((s) => s.closeDialog);
  const [groups, setGroups] = useState(node.group_ids);

  const submit = (event: SubmitEvent) => {
    event.preventDefault();
    if (sameGroups(groups, node.group_ids)) closeDialog();
    else save.mutate({ id: node.id, group_ids: groups }, { onSuccess: closeDialog });
  };

  return (
    <form onSubmit={submit}>
      <DialogTitle>Groups of {node.name}</DialogTitle>
      <GroupsField required value={groups} onChange={setGroups} />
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
