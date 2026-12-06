import { memo } from 'preact/compat';

import type { User } from '../api/types';
import { useClock } from '../lib/clock';
import { type DateNote, expiryNote, formatAgo, formatDate } from '../lib/format';
import { type Dialog, useUi } from '../state/ui';
import { UserStatusLabel } from './status';
import { UsageCell } from './usage-bar';

/** A row button that opens a dialog about this user. */
type RowAction = {
  kind: Extract<Dialog, { id: string }>['kind'];
  title: string;
  label: string;
  path: string;
};

const ACTIONS: readonly RowAction[] = [
  {
    kind: 'link',
    title: 'Link and QR code',
    label: 'Link for',
    path: 'M2 2h4.5v4.5H2zM9.5 2H14v4.5H9.5zM2 9.5h4.5V14H2zM9.5 9.5h1.75v1.75H9.5zM12.25 12.25H14V14h-1.75zM12.25 9.5H14M9.5 13.9v-.9',
  },
  {
    kind: 'edit-user',
    title: 'Edit',
    label: 'Edit',
    path: 'M10.6 2.9l2.5 2.5M2.5 13.5l.6-3.1 7.9-7.9a1.2 1.2 0 0 1 1.7 0l.8.8a1.2 1.2 0 0 1 0 1.7l-7.9 7.9z',
  },
  {
    kind: 'delete-user',
    title: 'Delete',
    label: 'Delete',
    path: 'M2.5 4h11M6 4V2.5h4V4M4 4l.6 9.5h6.8L12 4M6.6 6.5v4.5M9.4 6.5v4.5',
  },
];

// The time cells read the clock themselves, so only they re-render as time passes.

const sameNote = (a?: DateNote, b?: DateNote) => a?.tone === b?.tone && a?.text === b?.text;

function ExpiryNote({ at }: { at: number }) {
  const note = useClock((now) => expiryNote(at, now), sameNote);
  return note ? <small class={`note ${note.tone}`}>{note.text}</small> : null;
}

function Ago({ at }: { at: number }) {
  return <span>{useClock((now) => formatAgo(at, now))}</span>;
}

/**
 * One user: a table row on wide screens and a card below 900px (CSS only).
 * Memoised: a refetch re-renders only the rows whose user changed.
 */
export const UserCard = memo(function UserCard({
  user,
  nodeNames,
}: {
  user: User;
  nodeNames: ReadonlyMap<string, string>;
}) {
  const openDialog = useUi((s) => s.openDialog);

  return (
    <div class={user.status === 'revoked' ? 'row user is-off' : 'row user'} role="row">
      <div class="cell who" role="cell">
        <span class="row-name">{user.name}</span>
        <span class="uid">{user.id.slice(0, 8)}</span>
      </div>
      <UsageCell user={user} nodeNames={nodeNames} />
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
          <button
            key={action.kind}
            class="ib"
            type="button"
            title={action.title}
            aria-label={`${action.label} ${user.name}`}
            onClick={() => openDialog({ kind: action.kind, id: user.id })}
          >
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <path d={action.path} />
            </svg>
          </button>
        ))}
      </div>
    </div>
  );
});
