import { useTranslation } from 'react-i18next';
import { KeyRound } from 'lucide-react';
import { useState } from 'react';
import { toast } from 'sonner';

import type { MySignIn, Passkey } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { FormDialog } from '@/shared/components/form-dialog';
import { useClock } from '@/shared/lib/clock';
import { formatAgo, formatDate } from '@/shared/lib/format';
import { text } from '@/shared/lib/form';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Field, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useAddPasskey, useRemovePasskey } from '../api';

/** The admin's passkeys: each signs in alone or confirms a password sign-in. */
export function PasskeysCard({ mine }: { mine: MySignIn }) {
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<Passkey | null>(null);
  const remove = useRemovePasskey();
  const now = useClock((s) => Math.floor(s / 60) * 60);
  const { t } = useTranslation(['account', 'common', 'errors']);

  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle>{t('passkeys.title')}</CardTitle>
        <CardDescription>
          {mine.passkeys_available ? t('passkeys.description') : t('errors:passkeys_unavailable')}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        {mine.passkeys.length > 0 && (
          <ul className="divide-y rounded-md border">
            {mine.passkeys.map((k) => (
              <li key={k.id} className="flex items-center gap-3 px-3 py-2">
                <KeyRound className="size-4 text-muted-foreground" />
                <div className="grid min-w-0 flex-1 leading-tight">
                  <span className="truncate text-sm">{k.name}</span>
                  <span className="text-xs text-muted-foreground">
                    {t('passkeys.added', { date: formatDate(k.created_at) })} ·{' '}
                    {k.last_used
                      ? t('passkeys.used', { when: formatAgo(k.last_used, now) })
                      : t('passkeys.neverUsed')}
                  </span>
                </div>
                <Button variant="ghost" size="sm" onClick={() => setRemoving(k)}>
                  {t('common:remove')}
                </Button>
              </li>
            ))}
          </ul>
        )}
        {mine.passkeys_available && (
          <Button variant="outline" className="justify-self-start" onClick={() => setAdding(true)}>
            {t('enroll.passkey')}
          </Button>
        )}
      </CardContent>
      <AddPasskeyDialog open={adding} onOpenChange={setAdding} />
      <Confirm
        open={removing !== null}
        onOpenChange={(o) => !o && setRemoving(null)}
        title={t('passkeys.removeTitle', { name: removing?.name ?? '' })}
        description={t('passkeys.removeText')}
        action={t('common:remove')}
        onConfirm={() =>
          removing &&
          remove.mutate(removing.id, {
            onSuccess: () => toast.success(t('passkeys.removed')),
          })
        }
      />
    </Card>
  );
}

type DialogProps = { open: boolean; onOpenChange: (open: boolean) => void };

export function AddPasskeyDialog({ open, onOpenChange }: DialogProps) {
  const add = useAddPasskey({ inline: true });
  const { t } = useTranslation('account');
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      className="sm:max-w-sm"
      title={t('enroll.passkey')}
      description={t('passkeys.addDescription')}
      write={add}
      submit={add.isPending ? t('passkeys.waiting') : t('passkeys.continue')}
      onSubmit={(data, close) =>
        add.mutate(text(data, 'name').trim(), {
          onSuccess: () => (toast.success(t('passkeys.addedToast')), close()),
        })
      }
    >
      <Field>
        <FieldLabel htmlFor="passkey-name">{t('passkeys.name')}</FieldLabel>
        <Input
          id="passkey-name"
          name="name"
          placeholder={t('passkeys.namePlaceholder')}
          maxLength={64}
          autoFocus
          required
        />
      </Field>
    </FormDialog>
  );
}
