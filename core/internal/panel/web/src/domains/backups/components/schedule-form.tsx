import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { i18n } from '@/shared/i18n';

import { COUNT_PATTERN, parseCount } from '@/shared/lib/limits';
import { Button } from '@/shared/ui/button';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';

import { useSetBackupSettings } from '../api';
import type { BackupSettings } from '../types';

/** The intervals offered, in hours; a value set through the API shows as well. */
const INTERVALS = [6, 12, 24, 48, 168];

function intervalLabel(hours: number): string {
  if (hours === 24) return i18n.t('backups:interval.daily');
  if (hours === 168) return i18n.t('backups:interval.weekly');
  if (hours % 24 === 0) return i18n.t('backups:interval.days', { count: hours / 24 });
  return i18n.t('backups:interval.hours', { count: hours });
}

/** Whether scheduled snapshots run, how often, and how many are kept. */
export function ScheduleForm({ settings }: { settings: BackupSettings }) {
  const save = useSetBackupSettings({ inline: true });
  const [enabled, setEnabled] = useState(settings.enabled);
  const [hours, setHours] = useState(String(settings.interval_hours));
  const [keep, setKeep] = useState(String(settings.keep));
  const { t } = useTranslation(['backups', 'common']);
  const options = INTERVALS.includes(settings.interval_hours)
    ? INTERVALS
    : [...INTERVALS, settings.interval_hours];

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const count = parseCount(keep);
        if (count === undefined) return;
        save.mutate(
          { enabled, interval_hours: Number(hours), keep: count },
          { onSuccess: () => toast.success(t('scheduleSaved')) },
        );
      }}
    >
      <FieldGroup>
        <Field orientation="horizontal">
          <Switch id="backup-enabled" checked={enabled} onCheckedChange={setEnabled} />
          <FieldLabel htmlFor="backup-enabled">{t('schedule')}</FieldLabel>
        </Field>
        <Field>
          <FieldLabel>{t('howOften')}</FieldLabel>
          <Select value={hours} onValueChange={setHours} disabled={!enabled}>
            <SelectTrigger className="w-full sm:w-56" aria-label={t('howOften')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {options.map((h) => (
                <SelectItem key={h} value={String(h)}>
                  {intervalLabel(h)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor="backup-keep">{t('keep')}</FieldLabel>
          <Input
            id="backup-keep"
            inputMode="numeric"
            pattern={COUNT_PATTERN}
            required
            value={keep}
            onChange={(e) => setKeep(e.target.value)}
            className="w-40"
          />
          <FieldDescription>{t('keepHint')}</FieldDescription>
        </Field>
        {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
        <Button type="submit" className="w-fit" disabled={save.isPending}>
          {t('common:save')}
        </Button>
      </FieldGroup>
    </form>
  );
}
