import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import { text } from '@/shared/lib/form';
import { COUNT_PATTERN, parseCount } from '@/shared/lib/limits';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useSetNotifySettings } from '../api';
import type { NotifySettings } from '../types';

const FIELDS = ['expiry_warning_days', 'quota_warning_percent', 'node_offline_minutes'] as const;

/**
 * When the panel warns on its own: before expiry, near the traffic limit, a
 * silent node. readOnly shows them to a workspace admin, whose channels fire
 * at these thresholds but who cannot change them for the whole panel.
 */
export function ThresholdsCard({
  settings,
  readOnly,
}: {
  settings: NotifySettings;
  readOnly: boolean;
}) {
  const save = useSetNotifySettings({ inline: true });
  const { t } = useTranslation(['notifications', 'common']);
  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle>{t('warnings.title')}</CardTitle>
        <CardDescription>{t('warnings.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const data = new FormData(e.currentTarget);
            const next = { ...settings };
            for (const f of FIELDS) next[f] = parseCount(text(data, f)) ?? settings[f];
            save.mutate(next, { onSuccess: () => toast.success(t('warnings.saved')) });
          }}
        >
          <FieldGroup>
            {FIELDS.map((f) => (
              <Field key={f}>
                <FieldLabel htmlFor={`notify-${f}`}>{t(`warnings.${f}.label`)}</FieldLabel>
                <Input
                  id={`notify-${f}`}
                  name={f}
                  inputMode="numeric"
                  pattern={COUNT_PATTERN}
                  required
                  defaultValue={settings[f]}
                  disabled={readOnly}
                  className="w-40"
                />
                <FieldDescription>{t(`warnings.${f}.help`)}</FieldDescription>
              </Field>
            ))}
            {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
            {!readOnly && (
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
