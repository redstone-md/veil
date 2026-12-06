import { Fragment, type VNode } from 'preact';
import { useState } from 'preact/hooks';

import { useUser } from '../api/queries';
import type { User } from '../api/types';
import { Dialog } from '../components/dialog';
import { type Dialog as DialogState, useUi } from '../state/ui';
import { AddUser } from './add-user';
import { DeleteUser } from './delete-user';
import { EditUser, ResetKey } from './edit-user';
import { UserLink } from './user-link';
import './dialogs.css';

type View = { body: VNode; alert?: boolean; fit?: boolean };

/** What a dialog shows; null when there is nothing to show (its user is unknown). */
function viewOf(dialog: DialogState, user: User | undefined): View | null {
  if (dialog.kind === 'add-user') return { body: <AddUser /> };
  if (dialog.kind === 'add-node') return null; // The Nodes page (Task 14) adds it.
  if (!user) return null;
  switch (dialog.kind) {
    case 'edit-user':
      return { body: <EditUser user={user} /> };
    case 'reset-key':
      return { body: <ResetKey user={user} />, alert: true };
    case 'link':
      return { body: <UserLink user={user} />, fit: true };
    case 'delete-user':
      return { body: <DeleteUser user={user} />, alert: true };
  }
}

const stepOf = (dialog: DialogState) =>
  'id' in dialog ? `${dialog.kind}:${dialog.id}` : dialog.kind;

/**
 * Renders the store's dialog. After the store closes it, the last dialog
 * stays mounted until its close transition ends, and so does the user it was
 * about (a deleted user leaves the list before the dialog has closed).
 */
export function Dialogs() {
  const dialog = useUi((s) => s.dialog);
  const closeDialog = useUi((s) => s.closeDialog);
  const [shown, setShown] = useState(dialog);
  if (dialog !== null && dialog !== shown) setShown(dialog);
  const current = dialog ?? shown;

  const id = current && 'id' in current ? current.id : undefined;
  const user = useUser(id).data;
  const [lastUser, setLastUser] = useState(user);
  if (user && user !== lastUser) setLastUser(user);
  const subject = user ?? (lastUser?.id === id ? lastUser : undefined);

  const view = current && viewOf(current, subject);
  if (!current || !view) return null;
  const step = stepOf(current);
  return (
    <Dialog
      open={dialog !== null}
      step={step}
      alert={view.alert}
      fit={view.fit}
      onDismiss={closeDialog}
      onExited={() => setShown(null)}
    >
      <Fragment key={step}>{view.body}</Fragment>
    </Dialog>
  );
}
