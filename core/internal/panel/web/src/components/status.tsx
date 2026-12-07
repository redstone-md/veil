import type { ComponentChildren } from 'preact';

import type { UserStatus } from '../api/types';

/** ok: green dot. off: hollow dot, secondary text. bad: red dot and text. */
export type Tone = 'ok' | 'off' | 'bad';

/** A status as a dot plus a word (no pill). */
export function Status({ tone, children }: { tone: Tone; children: ComponentChildren }) {
  return (
    <span class={`status ${tone}`}>
      <i class="dot" />
      {children}
    </span>
  );
}

const USER_STATUS: Record<UserStatus, { label: string; tone: Tone }> = {
  active: { label: 'Active', tone: 'ok' },
  revoked: { label: 'Disabled', tone: 'off' },
  expired: { label: 'Expired', tone: 'bad' },
  quota_exceeded: { label: 'Over quota', tone: 'bad' },
};

export function UserStatusLabel({ status }: { status: UserStatus }) {
  const { label, tone } = USER_STATUS[status];
  return <Status tone={tone}>{label}</Status>;
}
