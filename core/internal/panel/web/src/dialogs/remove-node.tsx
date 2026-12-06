import { useDeleteNode } from '../api/queries';
import type { Node } from '../api/types';
import { DialogError, DialogTitle } from '../components/dialog';
import { PendingLabel } from '../components/pending-label';
import { useUi } from '../state/ui';

/** The confirmation before a node, or a waiting node's join command, is removed. */
export function RemoveNode({ node }: { node: Node }) {
  const remove = useDeleteNode();
  const closeDialog = useUi((s) => s.closeDialog);

  return (
    <>
      <DialogTitle>Remove {node.name}?</DialogTitle>
      <p class="dialog-lead">
        {node.state === 'waiting'
          ? 'Its join command stops working.'
          : 'The node stops getting user changes. To bring it back, add it again and run the new join command on its host.'}
      </p>
      <DialogError error={remove.error} />
      <div class="dialog-foot">
        <button class="btn" type="button" onClick={closeDialog}>
          Cancel
        </button>
        <button
          class="btn destructive"
          type="button"
          disabled={remove.isPending}
          onClick={() => remove.mutate(node.id, { onSuccess: closeDialog })}
        >
          <PendingLabel pending={remove.isPending} idle="Remove node" busy="Removing" />
        </button>
      </div>
    </>
  );
}
