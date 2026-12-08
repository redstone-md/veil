import { memo } from 'preact/compat';

import type { User } from '../api/types';
import { useClock } from '../lib/clock';
import { type DateNote, expiryNote, formatAgo, formatDate } from '../lib/format';
import { type Dialog, useUi } from '../state/ui';
import { type RowIcon, RowButton } from './row-button';
import { UserStatusLabel } from './status';
import { UsageCell } from './usage-bar';

/** A row button that opens a dialog about this user. */
type RowAction = {
  kind: Extract<Dialog, { id: string }>['kind'];
  icon: RowIcon;
  title: string;
  label: string;
};

const ACTIONS: readonly RowAction[] = [
  { kind: 'link', icon: 'link', title: 'Link and QR code', label: 'Link for' },
  { kind: 'edit-user', icon: 'edit', title: 'Edit', label: 'Edit' },
  { kind: 'delete-user', icon: 'remove', title: 'Delete', label: 'Delete' },
];

// The time cells read the clock themselves, so only they re-render as time passes.

const sameNote = (a?: DateNote, b?: DateNote) => a?.tone === b?.tone && a?.text === b?.text;

function ExpiryNote({ at }: { at: number }) {
  const note = useClock((now) => expiryNote(at, now), sameNote);
  return note ? <small class={`note ${note.tone}`}>{note.text}</small> : null;
}

/** "3 min ago", kept current by the clock. */
export function Ago({ at }: { at: number }) {
  return <span>{useClock((now) => formatAgo(at, now))}</span>;
}

/**
 * "2 of 3" devices, amber once at the limit (the next new device is
 * refused); just the count when the limit is unlimited or not loaded yet.
 */
function DeviceCount({ count, limit }: { count: number; limit: number | undefined }) {
  const full = limit !== undefined && limit > 0 && count >= limit;
  return (
    <div class={full ? 'cell num devices full' : 'cell num devices'} role="cell" data-k="Devices">
      <b>{count}</b>
      {limit ? <span class="of"> of {limit}</span> : null}
    </div>
  );
}

/**
 * One user: a table row on wide screens and a card below 900px (CSS only).
 * Memoised: a refetch re-renders only the rows whose user changed.
 */
export const UserCard = memo(function UserCard({
  user,
  nodeNames,
  defaultLimit,
}: {
  user: User;
  nodeNames: ReadonlyMap<string, string>;
  defaultLimit: number | undefined;
}) {
  const openDialog = useUi((s) => s.openDialog);

  return (
    <div class={user.status === 'revoked' ? 'row user is-off' : 'row user'} role="row">
      <div class="cell who" role="cell">
        <span class="row-name">{user.name}</span>
        <span class="uid">{user.id.slice(0, 8)}</span>
      </div>
      <UsageCell user={user} nodeNames={nodeNames} />
      <DeviceCount count={user.devices} limit={user.device_limit ?? defaultLimit} />
      <div class="cell user-status" role="cell">
        <UserStatusLabel status={user.status} />
      </div>
      <div class="cell expires" role="cell">
        {user.expires_at === undefined ? (
          <span class="dim">Never</span>
        ) : (
          <>
            <span>{formatDate(user.expires_at)}</span>
            <ExpiryNote at={user.expires_at} />
          </>
        )}
      </div>
      <div class="cell seen" role="cell">
        {user.last_seen === undefined ? (
          <span class="dim">Never</span>
        ) : (
          <Ago at={user.last_seen} />
        )}
      </div>
      <div class="cell acts" role="cell">
        {ACTIONS.map((action) => (
          <RowButton
            key={action.kind}
            icon={action.icon}
            title={action.title}
            label={`${action.label} ${user.name}`}
            onClick={() => openDialog({ kind: action.kind, id: user.id })}
          />
        ))}
      </div>
    </div>
  );
});
