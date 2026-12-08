import { Fragment, type VNode } from 'preact';
import { useState } from 'preact/hooks';

import { useUser } from '../api/queries';
import type { User } from '../api/types';
import { Dialog } from '../components/dialog';
import { type Dialog as DialogState, useUi } from '../state/ui';
import { AddNode } from './add-node';
import { AddUser } from './add-user';
import { EditDefaults } from './defaults';
import { DeleteUser } from './delete-user';
import { EditUser, ResetKey } from './edit-user';
import { AddGroup, DeleteGroup, RenameGroup } from './group';
import { NodeGroups } from './node-groups';
import { RemoveNode } from './remove-node';
import { UserLink } from './user-link';
import './dialogs.css';

type View = {
  body: VNode;
  alert?: boolean;
  fit?: boolean;
  /** Names a stage inside the same content (Add node's step 2): focus moves into it, nothing remounts. */
  stage?: string;
};

/**
 * What a dialog shows; null when there is nothing to show (a dialog about a
 * user the list no longer has). The return type has no undefined, so a kind
 * without a case does not compile.
 */
function viewOf(dialog: DialogState, user: User | undefined): View | null {
  switch (dialog.kind) {
    case 'add-user':
      return { body: <AddUser /> };
    case 'edit-user':
      return user ? { body: <EditUser user={user} /> } : null;
    case 'reset-key':
      return user ? { body: <ResetKey user={user} />, alert: true } : null;
    case 'link':
      return user ? { body: <UserLink user={user} />, fit: true } : null;
    case 'delete-user':
      return user ? { body: <DeleteUser user={user} />, alert: true } : null;
    case 'add-node':
      return { body: <AddNode issued={dialog.issued} />, stage: dialog.issued && 'issued' };
    case 'remove-node':
      return { body: <RemoveNode node={dialog.node} />, alert: true };
    case 'node-groups':
      return { body: <NodeGroups node={dialog.node} /> };
    case 'add-group':
      return { body: <AddGroup /> };
    case 'rename-group':
      return { body: <RenameGroup group={dialog.group} /> };
    case 'delete-group':
      return { body: <DeleteGroup group={dialog.group} />, alert: true };
    case 'edit-defaults':
      return { body: <EditDefaults defaults={dialog.defaults} /> };
  }
}

/** Which content the dialog shows: a new subject remounts it, so no state carries over. */
function stepOf(dialog: DialogState): string {
  if ('id' in dialog) return `${dialog.kind}:${dialog.id}`;
  if ('node' in dialog) return `${dialog.kind}:${dialog.node.id}`;
  if ('group' in dialog) return `${dialog.kind}:${dialog.group.id}`;
  return dialog.kind;
}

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
      step={view.stage ? `${step}:${view.stage}` : step}
      alert={view.alert}
      fit={view.fit}
      onDismiss={closeDialog}
      onExited={() => setShown(null)}
    >
      <Fragment key={step}>{view.body}</Fragment>
    </Dialog>
  );
}
