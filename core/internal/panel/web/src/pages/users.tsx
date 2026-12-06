import { ApiError } from '../api/client';
import { useNodes, useOverview, useUsers } from '../api/queries';
import type { Node, User } from '../api/types';
import { LiveStrip } from '../components/live-strip';
import { UsersTable } from '../components/users-table';
import { formatClock, monthName } from '../lib/format';
import { useUi } from '../state/ui';
import '../styles/table.css';

/** Case-insensitive match on the name or the full ID. */
function matches(user: User, filter: string): boolean {
  const needle = filter.trim().toLowerCase();
  return user.name.toLowerCase().includes(needle) || user.id.toLowerCase().includes(needle);
}

function nodeNames(nodes: readonly Node[] | undefined): ReadonlyMap<string, string> {
  return new Map(nodes?.map((n) => [n.id, n.name]));
}

/** A 401 signs the operator out; anything else means the panel is not answering. */
function notAnswering(error: Error | null): boolean {
  return error !== null && !(error instanceof ApiError && error.status === 401);
}

function StaleNotice({ since, onRetry }: { since: number | undefined; onRetry: () => void }) {
  return (
    <div class="notice" role="status">
      <span>
        The panel is not answering.
        {since !== undefined && ` These numbers are from ${formatClock(since)}.`}
      </span>
      <button class="btn" type="button" onClick={onRetry}>
        Retry
      </button>
    </div>
  );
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

export function Users() {
  const overview = useOverview();
  const users = useUsers();
  const nodes = useNodes();
  const filter = useUi((s) => s.filter);
  const setFilter = useUi((s) => s.setFilter);
  const openDialog = useUi((s) => s.openDialog);

  const stale = notAnswering(overview.error);
  const list = users.data;
  // Relative times are measured against the moment the list was fetched.
  const now = Math.floor((users.dataUpdatedAt || Date.now()) / 1000);
  const addUser = () => openDialog({ kind: 'add-user' });

  return (
    <>
      <LiveStrip overview={overview.data} updatedAt={overview.dataUpdatedAt} stale={stale} />
      {stale && (
        <StaleNotice
          since={overview.data && Math.floor(overview.dataUpdatedAt / 1000)}
          onRetry={() => void overview.refetch()}
        />
      )}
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
          month={monthName(now)}
          users={list?.filter((u) => matches(u, filter))}
          now={now}
          nodeNames={nodeNames(nodes.data)}
        />
      )}
    </>
  );
}
