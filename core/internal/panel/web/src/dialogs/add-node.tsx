import { Fragment } from 'preact';
import { useId, useState } from 'preact/hooks';

import { useCreateNode, useDefaults, useGroupOptions } from '../api/queries';
import { CopyButton } from '../components/copy-button';
import { DialogError, DialogTitle } from '../components/dialog';
import { PendingLabel } from '../components/pending-label';
import { Picker } from '../components/picker';
import { shortenToken } from '../lib/format';
import { type IssuedJoin, useUi } from '../state/ui';

/**
 * The command as shown: the token shortened, and each flag kept on one line
 * when it wraps. The full command holds the token's secret, so it is never
 * rendered; Copy writes it from the store.
 */
function commandParts({ command, token }: IssuedJoin): string[] {
  return command.replace(token, shortenToken(token)).split(/ (?=--)/);
}

/** The dialog's second step: the command to run on the node's host. */
function JoinCommandStep({ issued }: { issued: IssuedJoin }) {
  const closeDialog = useUi((s) => s.closeDialog);
  return (
    <>
      <div class="field first">
        <span class="field-label strong">Name</span>
        <span class="input static">{issued.name}</span>
      </div>
      <div class="field">
        <span class="field-label strong">Run on the node's host</span>
        <code class="cmd">
          {commandParts(issued).map((part, i) => (
            <Fragment key={part}>
              {i > 0 && ' '}
              <span>{part}</span>
            </Fragment>
          ))}
        </code>
        <p class="hint">
          The token works once and expires in 24 hours. The node shows up in the list when it
          connects.
        </p>
      </div>
      <div class="dialog-foot">
        <button class="btn" type="button" onClick={closeDialog}>
          Done
        </button>
        <CopyButton class="btn primary" text={issued.command} label="Copy command" autofocus />
      </div>
    </>
  );
}

/**
 * Add node in one dialog: step 1 names the node, picks its group (the
 * default group until changed) and creates its join command, step 2 shows
 * the command. Step 2 slides in beside step 1 (both
 * stay mounted); a dialog opened with `issued` (a waiting node's new
 * command) starts on step 2.
 */
export function AddNode({ issued }: { issued?: IssuedJoin }) {
  const create = useCreateNode();
  const openDialog = useUi((s) => s.openDialog);
  const closeDialog = useUi((s) => s.closeDialog);
  const groups = useGroupOptions().data ?? [];
  const defaultGroup = useDefaults().data?.group_id;
  const groupId = useId();
  const [name, setName] = useState('');
  const [picked, setPicked] = useState<string>();
  const group = picked ?? defaultGroup ?? '';
  const step = issued ? 2 : 1;

  const submit = (event: SubmitEvent) => {
    event.preventDefault();
    const trimmed = name.trim();
    // The browser has already flagged an empty name or no group.
    if (trimmed === '' || group === '') return;
    create.mutate(
      { name: trimmed, group_id: group },
      {
        onSuccess: (command) =>
          openDialog({ kind: 'add-node', issued: { ...command, name: trimmed } }),
      },
    );
  };

  return (
    <>
      <DialogTitle>Add node</DialogTitle>
      <div class="steps" data-step={step}>
        <form class="step" data-step-id="1" inert={step !== 1} onSubmit={submit}>
          <label class="field first">
            <span class="field-label strong">Name</span>
            <input
              class="input"
              type="text"
              required
              // At least one character that is not a space: the name is sent trimmed.
              pattern=".*\S.*"
              autofocus={step === 1}
              autocomplete="off"
              value={name}
              onInput={(event) => setName(event.currentTarget.value)}
            />
          </label>
          <div class="field">
            <label class="field-label strong" for={groupId}>
              Group
            </label>
            <Picker id={groupId} value={group} options={groups} onPick={setPicked} required />
          </div>
          <DialogError error={create.error} />
          <div class="dialog-foot">
            <button class="btn" type="button" onClick={closeDialog}>
              Cancel
            </button>
            <button class="btn primary" type="submit" disabled={create.isPending}>
              <PendingLabel pending={create.isPending} idle="Create join command" busy="Creating" />
            </button>
          </div>
        </form>
        <div class="step" data-step-id="2" inert={step !== 2}>
          {issued && <JoinCommandStep issued={issued} />}
        </div>
      </div>
    </>
  );
}
