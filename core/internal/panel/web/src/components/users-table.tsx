import type { User } from '../api/types';
import { useClock } from '../lib/clock';
import { monthName } from '../lib/format';
import { UserCard } from './user-card';
import './users-table.css';

const SKELETON_ROWS = 3;
/** The cells a loading row fills, by their grid area class. */
const SKELETON_CELLS = ['who', 'usage', 'devices', 'user-status', 'expires', 'seen'] as const;

function Head() {
  const month = useClock(monthName);
  return (
    <div class="row row-head" role="row">
      <div class="cell" role="columnheader">
        User
      </div>
      <div class="cell" role="columnheader">
        Usage in {month}
      </div>
      <div class="cell num" role="columnheader">
        Devices
      </div>
      <div class="cell" role="columnheader">
        Status
      </div>
      <div class="cell" role="columnheader">
        Expires
      </div>
      <div class="cell" role="columnheader">
        Last seen
      </div>
      <div class="cell" role="columnheader">
        <span class="sr-only">Actions</span>
      </div>
    </div>
  );
}

type Props = {
  /** Undefined while the first list is loading. */
  users: readonly User[] | undefined;
  nodeNames: ReadonlyMap<string, string>;
  /** The panel's device limit, for users who follow it; undefined while it loads. */
  defaultLimit: number | undefined;
};

/** The users table. Rows are keyed by user ID, so a refetch updates them in place. */
export function UsersTable({ users, nodeNames, defaultLimit }: Props) {
  return (
    <div class="table users" role="table" aria-label="Users" aria-busy={users === undefined}>
      <Head />
      {users === undefined
        ? Array.from({ length: SKELETON_ROWS }, (_, i) => (
            <div key={i} class="row user" role="row">
              {SKELETON_CELLS.map((area) => (
                <div key={area} class={`cell ${area}`} role="cell">
                  <i class="skel" />
                </div>
              ))}
            </div>
          ))
        : users.map((user) => (
            <UserCard key={user.id} user={user} nodeNames={nodeNames} defaultLimit={defaultLimit} />
          ))}
      {users?.length === 0 && (
        <div class="row-empty" role="row">
          <span role="cell">No users match this filter</span>
        </div>
      )}
    </div>
  );
}
