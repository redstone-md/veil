import { useDeleteUser } from '../api/queries';
import type { User } from '../api/types';
import { Confirmation } from '../components/dialog';
import { useUi } from '../state/ui';

/** The confirmation before a user is deleted. */
export function DeleteUser({ user }: { user: User }) {
  const remove = useDeleteUser();
  const closeDialog = useUi((s) => s.closeDialog);

  return (
    <Confirmation
      title={`Delete ${user.name}?`}
      idle="Delete user"
      busy="Deleting"
      request={remove}
      onConfirm={() => remove.mutate(user.id, { onSuccess: closeDialog })}
      onCancel={closeDialog}
    >
      Deleting disconnects them from every node, and their link stops working. This cannot be
      undone.
    </Confirmation>
  );
}
