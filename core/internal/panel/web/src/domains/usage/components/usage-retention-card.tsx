import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import { useSetDefaults } from '@/shared/api/defaults';
import type { Defaults } from '@/shared/api/types';
import { text } from '@/shared/lib/form';
import { COUNT_PATTERN, parseCount } from '@/shared/lib/limits';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

const FIELDS = [
  { key: 'usage_hourly_retention_days', fallback: 30 },
  { key: 'usage_daily_retention_days', fallback: 400 },
] as const;

/** How long traffic history is kept; maintenance drops older buckets. */
export function UsageRetentionCard({
  defaults,
  canSave,
}: {
  defaults: Defaults;
  canSave: boolean;
}) {
  const save = useSetDefaults({ inline: true });
  const { t } = useTranslation(['usage', 'common']);
  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle>{t('history.title')}</CardTitle>
        <CardDescription>{t('retention.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const form = new FormData(e.currentTarget);
            const [hourly, daily] = FIELDS.map((f) => parseCount(text(form, f.key)));
            if (hourly === undefined || daily === undefined) return;
            save.mutate(
              {
                ...defaults,
                usage_hourly_retention_days: hourly,
                usage_daily_retention_days: daily,
              },
              { onSuccess: () => toast.success(t('retention.saved')) },
            );
          }}
        >
          <FieldGroup>
            {FIELDS.map((f) => (
              <Field key={f.key}>
                <FieldLabel htmlFor={f.key}>{t(`retention.${f.key}.label`)}</FieldLabel>
                <Input
                  id={f.key}
                  name={f.key}
                  inputMode="numeric"
                  pattern={COUNT_PATTERN}
                  required
                  defaultValue={defaults[f.key] ?? f.fallback}
                  className="w-40"
                  disabled={!canSave}
                />
                <FieldDescription>{t(`retention.${f.key}.hint`)}</FieldDescription>
              </Field>
            ))}
            {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
            {canSave && (
              <Button type="submit" className="w-fit" disabled={save.isPending}>
                {t('common:save')}
              </Button>
            )}
          </FieldGroup>
        </form>
      </CardContent>
    </Card>
  );
}
