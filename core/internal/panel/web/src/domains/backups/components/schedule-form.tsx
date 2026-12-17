import { useState } from 'react';
import { toast } from 'sonner';

import { COUNT_PATTERN, parseCount } from '@/shared/lib/limits';
import { Button } from '@/shared/ui/button';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';

import { useSetBackupSettings } from '../api';
import type { BackupSettings } from '../types';

/** The intervals offered, in hours; a value set through the API shows as well. */
const INTERVALS = [
  { hours: 6, label: 'Every 6 hours' },
  { hours: 12, label: 'Every 12 hours' },
  { hours: 24, label: 'Daily' },
  { hours: 48, label: 'Every 2 days' },
  { hours: 168, label: 'Weekly' },
];

function intervalLabel(hours: number): string {
  return INTERVALS.find((i) => i.hours === hours)?.label ?? `Every ${hours} hours`;
}

/** Whether scheduled snapshots run, how often, and how many are kept. */
export function ScheduleForm({ settings }: { settings: BackupSettings }) {
  const save = useSetBackupSettings();
  const [enabled, setEnabled] = useState(settings.enabled);
  const [hours, setHours] = useState(String(settings.interval_hours));
  const [keep, setKeep] = useState(String(settings.keep));
  const options = INTERVALS.some((i) => i.hours === settings.interval_hours)
    ? INTERVALS
    : [
        ...INTERVALS,
        { hours: settings.interval_hours, label: intervalLabel(settings.interval_hours) },
      ];

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const count = parseCount(keep);
        if (count === undefined) return;
        save.mutate(
          { enabled, interval_hours: Number(hours), keep: count },
          { onSuccess: () => toast.success('Backup schedule saved') },
        );
      }}
    >
      <FieldGroup>
        <Field orientation="horizontal">
          <Switch id="backup-enabled" checked={enabled} onCheckedChange={setEnabled} />
          <FieldLabel htmlFor="backup-enabled">Take snapshots on a schedule</FieldLabel>
        </Field>
        <Field>
          <FieldLabel>How often</FieldLabel>
          <Select value={hours} onValueChange={setHours} disabled={!enabled}>
            <SelectTrigger className="w-full sm:w-56" aria-label="How often">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {options.map((i) => (
                <SelectItem key={i.hours} value={String(i.hours)}>
                  {i.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor="backup-keep">Snapshots to keep</FieldLabel>
          <Input
            id="backup-keep"
            inputMode="numeric"
            pattern={COUNT_PATTERN}
            required
            value={keep}
            onChange={(e) => setKeep(e.target.value)}
            className="w-40"
          />
          <FieldDescription>
            1 to 365. Older snapshots are deleted after each new one.
          </FieldDescription>
        </Field>
        {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
        <Button type="submit" className="w-fit" disabled={save.isPending}>
          Save
        </Button>
      </FieldGroup>
    </form>
  );
}
