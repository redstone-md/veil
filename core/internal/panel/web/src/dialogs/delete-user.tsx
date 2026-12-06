import { useDeleteUser } from '../api/queries';
import type { User } from '../api/types';
import { DialogError, DialogTitle } from '../components/dialog';
import { PendingLabel } from '../components/pending-label';
import { useUi } from '../state/ui';

/** The confirmation before a user is deleted. */
export function DeleteUser({ user }: { user: User }) {
  const remove = useDeleteUser();
  const closeDialog = useUi((s) => s.closeDialog);

  return (
    <>
      <DialogTitle>Delete {user.name}?</DialogTitle>
      <p class="dialog-lead">
        Deleting disconnects them from every node, and their link stops working. This cannot be
        undone.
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
          onClick={() => remove.mutate(user.id, { onSuccess: closeDialog })}
        >
          <PendingLabel pending={remove.isPending} idle="Delete user" busy="Deleting" />
        </button>
      </div>
    </>
  );
}
