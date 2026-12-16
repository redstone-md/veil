import { useState } from 'react';

import type { CreateUserBody, Group, PatchUserBody, ResetStrategy, User } from '@/shared/api/types';
import { text } from '@/shared/lib/form';
import {
  COUNT_PATTERN,
  dayOf,
  endOfDay,
  GB_PATTERN,
  gigabytesOf,
  parseCount,
  parseGigabytes,
} from '@/shared/lib/limits';
import { Checkbox } from '@/shared/ui/checkbox';
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
  FieldLegend,
  FieldSet,
} from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { parseTags, UserNotesFields } from './user-notes-fields';

type DeviceMode = 'default' | 'unlimited' | 'custom';
/** An expiry on a date (empty is never), or a number of days from the first connection. */
type ExpiryMode = 'date' | 'hold';

/** The traffic resets a user can have, in the words the form shows. */
export const RESET_STRATEGIES: { value: ResetStrategy; label: string }[] = [
  { value: 'month', label: 'Every month (1st, UTC)' },
  { value: 'week', label: 'Every week (Monday, UTC)' },
  { value: 'day', label: 'Every day (00:00 UTC)' },
  { value: 'rolling_30', label: 'Every 30 days from the start' },
  { value: 'never', label: 'Never (lifetime limit)' },
];

function deviceModeOf(user?: User): DeviceMode {
  if (!user || user.device_limit === null) return 'default';
  return user.device_limit === 0 ? 'unlimited' : 'custom';
}

/** What the form's fields hold, as the API wants it; absent fields stay as they are. */
export type UserFields = {
  name: string;
  quota?: number;
  expires?: number;
  groups: string[];
  devices: DeviceMode;
  deviceLimit?: number;
  expiryMode: ExpiryMode;
  holdDays?: number;
  strategy: ResetStrategy;
  note: string;
  tags: string[];
};

/** Reads the submitted form. */
export function readUserForm(form: HTMLFormElement): UserFields {
  const data = new FormData(form);
  return {
    name: text(data, 'name').trim(),
    quota: parseGigabytes(text(data, 'quota')),
    expires: endOfDay(text(data, 'expires')),
    groups: data.getAll('groups').filter((g): g is string => typeof g === 'string'),
    devices: (text(data, 'devices') || 'default') as DeviceMode,
    deviceLimit: parseCount(text(data, 'device_limit')),
    expiryMode: (text(data, 'expiry_mode') || 'date') as ExpiryMode,
    holdDays: parseCount(text(data, 'hold_days')),
    strategy: (text(data, 'reset_strategy') || 'month') as ResetStrategy,
    note: text(data, 'note').trim(),
    tags: parseTags(text(data, 'tags')),
  };
}

export function toCreateBody(f: UserFields): CreateUserBody {
  return {
    name: f.name,
    quota_bytes: f.quota,
    ...(f.expiryMode === 'hold' ? { on_hold_days: f.holdDays } : { expires_at: f.expires }),
    groups: f.groups.length ? f.groups : undefined,
    device_limit:
      f.devices === 'unlimited' ? 0 : f.devices === 'custom' ? f.deviceLimit : undefined,
    reset_strategy: f.strategy,
    note: f.note || undefined,
    tags: f.tags.length ? f.tags : undefined,
  };
}

export function toPatchBody(f: UserFields, fleet: boolean): PatchUserBody {
  return {
    ...(f.quota === undefined ? { clear_quota: true } : { quota_bytes: f.quota }),
    ...(f.expiryMode === 'hold'
      ? { on_hold_days: f.holdDays }
      : f.expires === undefined
        ? { clear_expiry: true, clear_on_hold: true }
        : { expires_at: f.expires }),
    ...(fleet && f.groups.length ? { groups: f.groups } : {}),
    ...(f.devices === 'default'
      ? { clear_device_limit: true }
      : { device_limit: f.devices === 'unlimited' ? 0 : f.deviceLimit }),
    reset_strategy: f.strategy,
    note: f.note,
    tags: f.tags,
  };
}

type Props = {
  user?: User;
  groups: Group[];
  defaultGroup?: string;
  defaultStrategy?: ResetStrategy;
  fleet: boolean;
};

/** Name, limits, groups, note and tags of a user; the name is fixed once created. */
export function UserFormFields({ user, groups, defaultGroup, defaultStrategy, fleet }: Props) {
  const [devices, setDevices] = useState<DeviceMode>(deviceModeOf(user));
  const [expiry, setExpiry] = useState<ExpiryMode>(
    user?.on_hold_days !== undefined ? 'hold' : 'date',
  );
  const chosen = new Set(user?.groups ?? (defaultGroup ? [defaultGroup] : []));
  return (
    <FieldGroup>
      {!user && (
        <Field>
          <FieldLabel htmlFor="user-name">Name</FieldLabel>
          <Input
            id="user-name"
            name="name"
            required
            maxLength={64}
            autoFocus
            placeholder="alice-phone"
            className="font-mono"
          />
          <FieldDescription>Shown in the user's app and in this panel.</FieldDescription>
        </Field>
      )}
      <div className="grid gap-4 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="user-quota">Traffic limit, GB</FieldLabel>
          <Input
            id="user-quota"
            name="quota"
            inputMode="decimal"
            pattern={GB_PATTERN}
            placeholder="No limit"
            defaultValue={user?.quota_bytes ? gigabytesOf(user.quota_bytes) : ''}
          />
        </Field>
        <Field>
          <FieldLabel>Traffic resets</FieldLabel>
          <Select
            name="reset_strategy"
            defaultValue={user?.reset_strategy ?? defaultStrategy ?? 'month'}
          >
            <SelectTrigger className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {RESET_STRATEGIES.map((r) => (
                <SelectItem key={r.value} value={r.value}>
                  {r.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field>
          <FieldLabel>Expiry</FieldLabel>
          <Select
            name="expiry_mode"
            value={expiry}
            onValueChange={(v) => setExpiry(v as ExpiryMode)}
          >
            <SelectTrigger className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="date">On a date</SelectItem>
              <SelectItem value="hold">From first connection</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        {expiry === 'date' ? (
          <Field>
            <FieldLabel htmlFor="user-expires">Expires</FieldLabel>
            <Input
              id="user-expires"
              name="expires"
              type="date"
              defaultValue={user?.expires_at ? dayOf(user.expires_at) : ''}
            />
          </Field>
        ) : (
          <Field>
            <FieldLabel htmlFor="user-hold">Days after first connection</FieldLabel>
            <Input
              id="user-hold"
              name="hold_days"
              inputMode="numeric"
              pattern={COUNT_PATTERN}
              required
              defaultValue={user?.on_hold_days ?? 30}
            />
          </Field>
        )}
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field>
          <FieldLabel>Devices</FieldLabel>
          <Select name="devices" value={devices} onValueChange={(v) => setDevices(v as DeviceMode)}>
            <SelectTrigger className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="default">Panel default</SelectItem>
              <SelectItem value="unlimited">Unlimited</SelectItem>
              <SelectItem value="custom">Set a number</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        {devices === 'custom' && (
          <Field>
            <FieldLabel htmlFor="user-devices">How many</FieldLabel>
            <Input
              id="user-devices"
              name="device_limit"
              inputMode="numeric"
              pattern={COUNT_PATTERN}
              required
              defaultValue={user?.device_limit || ''}
            />
          </Field>
        )}
      </div>
      {fleet && groups.length > 0 && (
        <FieldSet>
          <FieldLegend variant="label">Groups</FieldLegend>
          <FieldDescription>The user's link carries every node of these groups.</FieldDescription>
          <div className="grid gap-2 sm:grid-cols-2">
            {groups.map((g) => (
              <Label key={g.id} className="flex items-center gap-2 font-normal">
                <Checkbox name="groups" value={g.id} defaultChecked={chosen.has(g.id)} />
                {g.name}
                <span className="text-xs text-muted-foreground">{g.nodes} nodes</span>
              </Label>
            ))}
          </div>
        </FieldSet>
      )}
      <UserNotesFields user={user} />
    </FieldGroup>
  );
}
