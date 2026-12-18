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

/** How long the audit log keeps entries; maintenance drops older ones. */
export function RetentionCard({ defaults, canSave }: { defaults: Defaults; canSave: boolean }) {
  const save = useSetDefaults({ inline: true });
  const { t } = useTranslation(['audit', 'common']);
  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle>{t('page.title')}</CardTitle>
        <CardDescription>{t('retention.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const days = parseCount(text(new FormData(e.currentTarget), 'retention'));
            if (days === undefined) return;
            save.mutate(
              { ...defaults, audit_retention_days: days },
              { onSuccess: () => toast.success(t('retention.saved')) },
            );
          }}
        >
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="audit-retention">{t('retention.label')}</FieldLabel>
              <Input
                id="audit-retention"
                name="retention"
                inputMode="numeric"
                pattern={COUNT_PATTERN}
                required
                defaultValue={defaults.audit_retention_days ?? 365}
                className="w-40"
                disabled={!canSave}
              />
              <FieldDescription>{t('retention.hint')}</FieldDescription>
            </Field>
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
