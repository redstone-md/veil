import { useDeleteNode } from '../api/queries';
import type { Node } from '../api/types';
import { Confirmation } from '../components/dialog';
import { useUi } from '../state/ui';

/** The confirmation before a node, or a waiting node's join command, is removed. */
export function RemoveNode({ node }: { node: Node }) {
  const remove = useDeleteNode();
  const closeDialog = useUi((s) => s.closeDialog);

  return (
    <Confirmation
      title={`Remove ${node.name}?`}
      idle="Remove node"
      busy="Removing"
      request={remove}
      onConfirm={() => remove.mutate(node.id, { onSuccess: closeDialog })}
      onCancel={closeDialog}
    >
      {node.state === 'waiting'
        ? 'Its join command stops working.'
        : 'The node stops getting user changes and keeps serving the users it has. To bring it back, add it again and restart the node with the new join command.'}
    </Confirmation>
  );
}
