import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import { useMode } from '@/app/mode';
import { useCan } from '@/domains/access/api';
import { RetentionCard } from '@/domains/audit/components/retention-card';
import { BackupsCard } from '@/domains/backups/components/backups-card';
import { UsageRetentionCard } from '@/domains/usage/components/usage-retention-card';
import { RESET_STRATEGIES, resetStrategyLabel } from '@/domains/users/labels';
import { PageTitle } from '@/shared/components/page-title';
import { text } from '@/shared/lib/form';
import { oneOf } from '@/shared/lib/one-of';
import { COUNT_PATTERN, parseCount } from '@/shared/lib/limits';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Skeleton } from '@/shared/ui/skeleton';

import { useDefaults, useGroups, useSetDefaults } from './api';

/** What new users start with, and the device limit of users who follow the default. */
export function SettingsPage() {
  const fleet = useMode() === 'fleet';
  const defaults = useDefaults().data;
  const groups = useGroups().data ?? [];
  const save = useSetDefaults({ inline: true });
  const can = useCan();
  const canSave = can('settings:write');
  const { t } = useTranslation(['groups', 'common']);

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle title={t('defaults.title')} summary={t('defaults.summary')} />
      {!defaults ? (
        <Skeleton className="h-56 max-w-xl" />
      ) : (
        <Card className="max-w-xl">
          <CardHeader>
            <CardTitle>{t('defaults.newUsers')}</CardTitle>
            <CardDescription>{t('defaults.newUsersHint')}</CardDescription>
          </CardHeader>
          <CardContent>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                const data = new FormData(e.currentTarget);
                const limit = text(data, 'device_limit').trim();
                save.mutate(
                  {
                    group_id: text(data, 'group_id') || defaults.group_id,
                    device_limit: limit === '' ? 0 : (parseCount(limit) ?? defaults.device_limit),
                    reset_strategy:
                      oneOf(RESET_STRATEGIES, text(data, 'reset_strategy')) ??
                      defaults.reset_strategy,
                  },
                  { onSuccess: () => toast.success(t('defaults.saved')) },
                );
              }}
            >
              <FieldGroup>
                {fleet && (
                  <Field>
                    <FieldLabel>{t('defaults.group')}</FieldLabel>
                    <Select name="group_id" defaultValue={defaults.group_id}>
                      <SelectTrigger className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {groups.map((g) => (
                          <SelectItem key={g.id} value={g.id}>
                            {g.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </Field>
                )}
                <Field>
                  <FieldLabel htmlFor="device-limit">{t('defaults.devices')}</FieldLabel>
                  <Input
                    id="device-limit"
                    name="device_limit"
                    inputMode="numeric"
                    pattern={COUNT_PATTERN}
                    placeholder={t('defaults.unlimited')}
                    defaultValue={defaults.device_limit || ''}
                    className="w-40"
                  />
                  <FieldDescription>{t('defaults.devicesHint')}</FieldDescription>
                </Field>
                <Field>
                  <FieldLabel>{t('defaults.reset')}</FieldLabel>
                  <Select name="reset_strategy" defaultValue={defaults.reset_strategy}>
                    <SelectTrigger className="w-full sm:w-72">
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
                  <FieldDescription>{t('defaults.resetHint')}</FieldDescription>
                </Field>
                {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
                {canSave ? (
                  <Button type="submit" className="w-fit" disabled={save.isPending}>
                    {t('common:save')}
                  </Button>
                ) : (
                  <FieldDescription>{t('defaults.readOnly')}</FieldDescription>
                )}
              </FieldGroup>
            </form>
          </CardContent>
        </Card>
      )}
      {defaults && <RetentionCard defaults={defaults} canSave={canSave} />}
      {defaults && <UsageRetentionCard defaults={defaults} canSave={canSave} />}
      {can('backups:manage') && <BackupsCard />}
    </div>
  );
}
