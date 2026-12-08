import { useMemo } from 'preact/hooks';

import { useDefaults, useNodeNames, useUsers } from '../api/queries';
import type { User } from '../api/types';
import { Live } from '../components/live-strip';
import { UsersTable } from '../components/users-table';
import { useUi } from '../state/ui';
import '../styles/table.css';

/** Case-insensitive match on the name or the full ID. */
function matches(user: User, filter: string): boolean {
  const needle = filter.trim().toLowerCase();
  return user.name.toLowerCase().includes(needle) || user.id.toLowerCase().includes(needle);
}

function EmptyUsers({ onAdd }: { onAdd: () => void }) {
  return (
    <div class="empty">
      <h2 class="empty-title">No users yet</h2>
      <p class="empty-text">
        Add a user and the panel creates their key and a link. They open the link, or scan its QR
        code, in the Veil app.
      </p>
      <button class="btn primary" type="button" onClick={onAdd}>
        Add user
      </button>
    </div>
  );
}

/**
 * Users: the live strip, the toolbar and the table. It re-renders only when
 * the list, the node names, the default device limit or the filter change; the live numbers and the
 * clock update their own components.
 */
export function Users() {
  const list = useUsers().data;
  const namePairs = useNodeNames().data;
  const nodeNames = useMemo(() => new Map(namePairs), [namePairs]);
  const defaultLimit = useDefaults().data?.device_limit;
  const filter = useUi((s) => s.filter);
  const setFilter = useUi((s) => s.setFilter);
  const openDialog = useUi((s) => s.openDialog);

  const addUser = () => openDialog({ kind: 'add-user' });

  return (
    <>
      <Live />
      <div class="toolbar">
        <h1 class="page-title">Users {list && <span class="count">{list.length}</span>}</h1>
        <input
          class="input filter"
          type="search"
          placeholder="Filter by name or ID"
          aria-label="Filter users"
          value={filter}
          onInput={(event) => setFilter(event.currentTarget.value)}
        />
        <button class="btn primary" type="button" onClick={addUser}>
          Add user
        </button>
      </div>
      {list?.length === 0 ? (
        <EmptyUsers onAdd={addUser} />
      ) : (
        <UsersTable
          users={list?.filter((u) => matches(u, filter))}
          nodeNames={nodeNames}
          defaultLimit={defaultLimit}
        />
      )}
    </>
  );
}
