import { useTranslation } from 'react-i18next';
import { useState } from 'react';

import type { CreateUserBody, Group, PatchUserBody, ResetStrategy, User } from '@/shared/api/types';
import { text } from '@/shared/lib/form';
import { oneOf } from '@/shared/lib/one-of';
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

import { panelDefaultLabel, RESET_STRATEGIES, resetStrategyLabel } from '../labels';
import { parseTags, UserNotesFields } from './user-notes-fields';

const DEVICE_MODES = ['default', 'unlimited', 'custom'] as const;
type DeviceMode = (typeof DEVICE_MODES)[number];
/** An expiry on a date (empty is never), or a number of days from the first connection. */
const EXPIRY_MODES = ['date', 'hold'] as const;
type ExpiryMode = (typeof EXPIRY_MODES)[number];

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
export function readUserForm(data: FormData): UserFields {
  return {
    name: text(data, 'name').trim(),
    quota: parseGigabytes(text(data, 'quota')),
    expires: endOfDay(text(data, 'expires')),
    groups: data.getAll('groups').filter((g): g is string => typeof g === 'string'),
    devices: oneOf(DEVICE_MODES, text(data, 'devices')) ?? 'default',
    deviceLimit: parseCount(text(data, 'device_limit')),
    expiryMode: oneOf(EXPIRY_MODES, text(data, 'expiry_mode')) ?? 'date',
    holdDays: parseCount(text(data, 'hold_days')),
    strategy: oneOf(RESET_STRATEGIES, text(data, 'reset_strategy')) ?? 'month',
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
  const { t } = useTranslation(['users', 'common']);
  const [devices, setDevices] = useState<DeviceMode>(deviceModeOf(user));
  const [expiry, setExpiry] = useState<ExpiryMode>(
    user?.on_hold_days !== undefined ? 'hold' : 'date',
  );
  const chosen = new Set(user?.groups ?? (defaultGroup ? [defaultGroup] : []));
  return (
    <FieldGroup>
      {!user && (
        <Field>
          <FieldLabel htmlFor="user-name">{t('form.name')}</FieldLabel>
          <Input
            id="user-name"
            name="name"
            required
            maxLength={64}
            autoFocus
            placeholder={t('form.namePlaceholder')}
            className="font-mono"
          />
          <FieldDescription>{t('form.nameHint')}</FieldDescription>
        </Field>
      )}
      <div className="grid gap-4 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="user-quota">{t('form.quota')}</FieldLabel>
          <Input
            id="user-quota"
            name="quota"
            inputMode="decimal"
            pattern={GB_PATTERN}
            placeholder={t('common:noLimit')}
            defaultValue={user?.quota_bytes ? gigabytesOf(user.quota_bytes) : ''}
          />
        </Field>
        <Field>
          <FieldLabel>{t('form.resets')}</FieldLabel>
          <Select
            name="reset_strategy"
            defaultValue={user?.reset_strategy ?? defaultStrategy ?? 'month'}
          >
            <SelectTrigger className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {RESET_STRATEGIES.map((r) => (
                <SelectItem key={r} value={r}>
                  {resetStrategyLabel(r)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field>
          <FieldLabel>{t('form.expiry')}</FieldLabel>
          <Select
            name="expiry_mode"
            value={expiry}
            onValueChange={(v) => setExpiry((e) => oneOf(EXPIRY_MODES, v) ?? e)}
          >
            <SelectTrigger className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="date">{t('form.onDate')}</SelectItem>
              <SelectItem value="hold">{t('form.fromFirst')}</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        {expiry === 'date' ? (
          <Field>
            <FieldLabel htmlFor="user-expires">{t('col.expires')}</FieldLabel>
            <Input
              id="user-expires"
              name="expires"
              type="date"
              defaultValue={user?.expires_at ? dayOf(user.expires_at) : ''}
            />
          </Field>
        ) : (
          <Field>
            <FieldLabel htmlFor="user-hold">{t('form.holdDays')}</FieldLabel>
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
          <FieldLabel>{t('col.devices')}</FieldLabel>
          <Select
            name="devices"
            value={devices}
            onValueChange={(v) => setDevices((d) => oneOf(DEVICE_MODES, v) ?? d)}
          >
            <SelectTrigger className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="default">
                {user?.device_limit === null
                  ? panelDefaultLabel(user.effective_device_limit)
                  : t('form.panelDefault')}
              </SelectItem>
              <SelectItem value="unlimited">{t('form.unlimited')}</SelectItem>
              <SelectItem value="custom">{t('form.custom')}</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        {devices === 'custom' && (
          <Field>
            <FieldLabel htmlFor="user-devices">{t('form.howMany')}</FieldLabel>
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
          <FieldLegend variant="label">{t('form.groups')}</FieldLegend>
          <FieldDescription>{t('form.groupsHint')}</FieldDescription>
          <div className="grid gap-2 sm:grid-cols-2">
            {groups.map((g) => (
              <Label key={g.id} className="flex items-center gap-2 font-normal">
                <Checkbox name="groups" value={g.id} defaultChecked={chosen.has(g.id)} />
                {g.name}
                <span className="text-xs text-muted-foreground">
                  {t('form.nodes', { count: g.nodes })}
                </span>
              </Label>
            ))}
          </div>
        </FieldSet>
      )}
      <UserNotesFields user={user} />
    </FieldGroup>
  );
}
