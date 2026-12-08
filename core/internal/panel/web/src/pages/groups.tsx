import { memo } from 'preact/compat';

import { useDefaults, useGroups } from '../api/queries';
import type { Defaults, Group } from '../api/types';
import { RowButton } from '../components/row-button';
import { useUi } from '../state/ui';
import '../styles/table.css';
import '../styles/info.css';
import './groups.css';

const SKELETON_ROWS = 2;
/** The cells a loading row fills, by their class. */
const SKELETON_CELLS = ['who', 'num', 'num'] as const;

function Head() {
  return (
    <div class="row row-head" role="row">
      <div class="cell" role="columnheader">
        Group
      </div>
      <div class="cell num" role="columnheader">
        Nodes
      </div>
      <div class="cell num" role="columnheader">
        Users
      </div>
      <div class="cell" role="columnheader">
        <span class="sr-only">Actions</span>
      </div>
    </div>
  );
}

/** One group. Memoised: a poll re-renders only the rows whose group changed. */
const GroupRow = memo(function GroupRow({ group }: { group: Group }) {
  const openDialog = useUi((s) => s.openDialog);
  return (
    <div class="row group" role="row">
      <div class="cell who" role="cell">
        <span class="row-name">{group.name}</span>
      </div>
      <div class="cell num" role="cell" data-k="Nodes">
        {group.nodes}
      </div>
      <div class="cell num" role="cell" data-k="Users">
        {group.users}
      </div>
      <div class="cell acts" role="cell">
        <RowButton
          icon="edit"
          title="Rename"
          label={`Rename ${group.name}`}
          onClick={() => openDialog({ kind: 'rename-group', group })}
        />
        <RowButton
          icon="remove"
          title="Delete"
          label={`Delete ${group.name}`}
          onClick={() => openDialog({ kind: 'delete-group', group })}
        />
      </div>
    </div>
  );
});

/** The groups table; there is always one, the default group. */
function GroupsTable({ groups }: { groups: readonly Group[] | undefined }) {
  return (
    <div class="table groups" role="table" aria-label="Groups" aria-busy={groups === undefined}>
      <Head />
      {groups === undefined
        ? Array.from({ length: SKELETON_ROWS }, (_, i) => (
            <div key={i} class="row group" role="row">
              {SKELETON_CELLS.map((cell, j) => (
                <div key={j} class={`cell ${cell}`} role="cell">
                  <i class="skel" />
                </div>
              ))}
            </div>
          ))
        : groups.map((group) => <GroupRow key={group.id} group={group} />)}
    </div>
  );
}

/** "3 per user", or "Unlimited". */
const limitText = (limit: number) => (limit === 0 ? 'Unlimited' : `${limit} per user`);

/** The defaults below the table, and the button that edits them. */
function DefaultsInfo({
  defaults,
  groups,
}: {
  defaults: Defaults | undefined;
  groups: readonly Group[] | undefined;
}) {
  const openDialog = useUi((s) => s.openDialog);
  const group = groups?.find((g) => g.id === defaults?.group_id);
  return (
    <section class="info" aria-label="Defaults">
      <h2 class="info-title">Defaults</h2>
      <dl class="facts">
        <div>
          <dt>Group for new users</dt>
          <dd>{group?.name ?? '–'}</dd>
        </div>
        <div>
          <dt>Device limit</dt>
          <dd>{defaults ? limitText(defaults.device_limit) : '–'}</dd>
        </div>
      </dl>
      <button
        class="btn"
        type="button"
        disabled={!defaults}
        onClick={() => defaults && openDialog({ kind: 'edit-defaults', defaults })}
      >
        Edit defaults
      </button>
    </section>
  );
}

/**
 * Groups: each group with how many nodes and users it has, then the
 * defaults. A user's link carries the nodes of every group they are in.
 */
export function Groups() {
  const list = useGroups().data;
  const defaults = useDefaults().data;
  const openDialog = useUi((s) => s.openDialog);

  return (
    <>
      <div class="toolbar">
        <h1 class="page-title">Groups {list && <span class="count">{list.length}</span>}</h1>
        <button class="btn primary" type="button" onClick={() => openDialog({ kind: 'add-group' })}>
          Add group
        </button>
      </div>
      <GroupsTable groups={list} />
      <DefaultsInfo defaults={defaults} groups={list} />
    </>
  );
}
