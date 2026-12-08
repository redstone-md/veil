import { useState } from 'preact/hooks';

import { useCreateGroup, useDeleteGroup, useRenameGroup } from '../api/queries';
import type { Group } from '../api/types';
import { DialogError, DialogTitle } from '../components/dialog';
import { PendingLabel } from '../components/pending-label';
import { useUi } from '../state/ui';

type NameFormProps = {
  title: string;
  initial: string;
  idle: string;
  busy: string;
  pending: boolean;
  error: Error | null;
  onSave: (name: string) => void;
};

/** A group's name, for Add group and Rename. */
function GroupNameForm({ title, initial, idle, busy, pending, error, onSave }: NameFormProps) {
  const closeDialog = useUi((s) => s.closeDialog);
  const [name, setName] = useState(initial);

  const submit = (event: SubmitEvent) => {
    event.preventDefault();
    const trimmed = name.trim();
    // The browser has already flagged an empty name.
    if (trimmed === '') return;
    if (trimmed === initial) closeDialog();
    else onSave(trimmed);
  };

  return (
    <form onSubmit={submit}>
      <DialogTitle>{title}</DialogTitle>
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
      <DialogError error={error} />
      <div class="dialog-foot">
        <button class="btn" type="button" onClick={closeDialog}>
          Cancel
        </button>
        <button class="btn primary" type="submit" disabled={pending}>
          <PendingLabel pending={pending} idle={idle} busy={busy} />
        </button>
      </div>
    </form>
  );
}

export function AddGroup() {
  const create = useCreateGroup();
  const closeDialog = useUi((s) => s.closeDialog);
  return (
    <GroupNameForm
      title="Add group"
      initial=""
      idle="Add group"
      busy="Adding"
      pending={create.isPending}
      error={create.error}
      onSave={(name) => create.mutate(name, { onSuccess: closeDialog })}
    />
  );
}

export function RenameGroup({ group }: { group: Group }) {
  const rename = useRenameGroup();
  const closeDialog = useUi((s) => s.closeDialog);
  return (
    <GroupNameForm
      title={`Rename ${group.name}`}
      initial={group.name}
      idle="Save"
      busy="Saving"
      pending={rename.isPending}
      error={rename.error}
      onSave={(name) => rename.mutate({ id: group.id, name }, { onSuccess: closeDialog })}
    />
  );
}

/** The confirmation before a group is deleted. The server refuses a group in use, and says why. */
export function DeleteGroup({ group }: { group: Group }) {
  const remove = useDeleteGroup();
  const closeDialog = useUi((s) => s.closeDialog);

  return (
    <>
      <DialogTitle>Delete {group.name}?</DialogTitle>
      <p class="dialog-lead">This cannot be undone.</p>
      <DialogError error={remove.error} />
      <div class="dialog-foot">
        <button class="btn" type="button" onClick={closeDialog}>
          Cancel
        </button>
        <button
          class="btn destructive"
          type="button"
          disabled={remove.isPending}
          onClick={() => remove.mutate(group.id, { onSuccess: closeDialog })}
        >
          <PendingLabel pending={remove.isPending} idle="Delete group" busy="Deleting" />
        </button>
      </div>
    </>
  );
}
