import { toast } from 'sonner';

import { useSetDefaults } from '@/domains/groups/api';
import type { Defaults } from '@/shared/api/types';
import { text } from '@/shared/lib/form';
import { COUNT_PATTERN, parseCount } from '@/shared/lib/limits';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

const FIELDS = [
  {
    key: 'usage_hourly_retention_days',
    label: 'Keep hourly traffic for (days)',
    hint: '7 to 90 days. The default is 30. Charts up to 7 days use it.',
    fallback: 30,
  },
  {
    key: 'usage_daily_retention_days',
    label: 'Keep daily traffic for (days)',
    hint: '30 to 3650 days. The default is 400. Charts of 30 days and more use it.',
    fallback: 400,
  },
] as const;

/** How long traffic history is kept; maintenance drops older buckets. */
export function UsageRetentionCard({
  defaults,
  canSave,
}: {
  defaults: Defaults;
  canSave: boolean;
}) {
  const save = useSetDefaults();
  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle>Traffic history</CardTitle>
        <CardDescription>
          Hourly buckets add up into daily ones when a UTC day ends. Older buckets are deleted
          within a minute of passing the limit.
        </CardDescription>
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
              { onSuccess: () => toast.success('Traffic history retention saved') },
            );
          }}
        >
          <FieldGroup>
            {FIELDS.map((f) => (
              <Field key={f.key}>
                <FieldLabel htmlFor={f.key}>{f.label}</FieldLabel>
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
                <FieldDescription>{f.hint}</FieldDescription>
              </Field>
            ))}
            {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
            {canSave && (
              <Button type="submit" className="w-fit" disabled={save.isPending}>
                Save
              </Button>
            )}
          </FieldGroup>
        </form>
      </CardContent>
    </Card>
  );
}
