import { toast } from 'sonner';

import { text } from '@/shared/lib/form';
import { COUNT_PATTERN, parseCount } from '@/shared/lib/limits';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useSetNotifySettings } from '../api';
import type { NotifySettings } from '../types';

const FIELDS: {
  key: keyof NotifySettings;
  label: string;
  help: string;
}[] = [
  {
    key: 'expiry_warning_days',
    label: 'Warn before expiry (days)',
    help: '1 to 60. Sent once per user and expiry date.',
  },
  {
    key: 'quota_warning_percent',
    label: 'Warn at traffic used (%)',
    help: '50 to 99. Sent once per user and traffic period.',
  },
  {
    key: 'node_offline_minutes',
    label: 'Node offline after (minutes)',
    help: '1 to 1440 minutes without contact.',
  },
];

/** When the panel warns on its own: before expiry, near the traffic limit, a silent node. */
export function ThresholdsCard({ settings }: { settings: NotifySettings }) {
  const save = useSetNotifySettings();
  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle>Warnings</CardTitle>
        <CardDescription>
          When the panel sends expiry, traffic and node offline events.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const data = new FormData(e.currentTarget);
            const next = { ...settings };
            for (const f of FIELDS) next[f.key] = parseCount(text(data, f.key)) ?? settings[f.key];
            save.mutate(next, { onSuccess: () => toast.success('Warnings saved') });
          }}
        >
          <FieldGroup>
            {FIELDS.map((f) => (
              <Field key={f.key}>
                <FieldLabel htmlFor={`notify-${f.key}`}>{f.label}</FieldLabel>
                <Input
                  id={`notify-${f.key}`}
                  name={f.key}
                  inputMode="numeric"
                  pattern={COUNT_PATTERN}
                  required
                  defaultValue={settings[f.key]}
                  className="w-40"
                />
                <FieldDescription>{f.help}</FieldDescription>
              </Field>
            ))}
            {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
            <Button type="submit" className="w-fit" disabled={save.isPending}>
              Save
            </Button>
          </FieldGroup>
        </form>
      </CardContent>
    </Card>
  );
}
