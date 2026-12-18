import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import { useGroups } from '@/domains/groups/api';
import { useMode } from '@/domains/nodes/mode';
import { useSetDefaults } from '@/shared/api/defaults';
import type { Defaults } from '@/shared/api/types';
import { text } from '@/shared/lib/form';
import { COUNT_PATTERN, parseCount } from '@/shared/lib/limits';
import { oneOf } from '@/shared/lib/one-of';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { RESET_STRATEGIES, resetStrategyLabel } from '../labels';

type Props = { defaults: Defaults; canSave: boolean };

/** What new users start with, and the device limit of users who follow the default. */
export function NewUserDefaultsCard({ defaults, canSave }: Props) {
  const fleet = useMode() === 'fleet';
  const groups = useGroups().data ?? [];
  const save = useSetDefaults({ inline: true });
  const { t } = useTranslation(['users', 'common']);

  return (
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
            const typed = text(data, 'device_limit').trim();
            // Empty is no limit; anything else has to be a count, as the field's pattern asks.
            const deviceLimit = typed === '' ? 0 : parseCount(typed);
            if (deviceLimit === undefined) return;
            save.mutate(
              {
                group_id: text(data, 'group_id') || defaults.group_id,
                device_limit: deviceLimit,
                reset_strategy:
                  oneOf(RESET_STRATEGIES, text(data, 'reset_strategy')) ?? defaults.reset_strategy,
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
  );
}
