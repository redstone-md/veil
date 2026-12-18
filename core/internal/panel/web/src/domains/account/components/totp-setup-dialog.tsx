import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import { type ReactNode, useState } from 'react';
import { toast } from 'sonner';

import { KEYS } from '@/shared/api/keys';
import { FormDialog } from '@/shared/components/form-dialog';
import { SecretValue } from '@/shared/components/secret-once';
import { text } from '@/shared/lib/form';
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';

import { useConfirmTotp, useStartTotp } from '../api';
import { RecoveryCodes } from './recovery-codes';

/**
 * Sets up an authenticator app: a new secret as a QR code, a code from the
 * app to prove it was added, then the recovery codes, shown once. `trigger`
 * opens it; each opening starts over with a fresh secret, since an
 * unconfirmed one never counts. Keep it mounted without a trigger once the
 * app is on, or the recovery codes vanish with it.
 */
export function TotpSetupDialog({ trigger }: { trigger?: ReactNode }) {
  const start = useStartTotp({ inline: true });
  const confirm = useConfirmTotp({ inline: true });
  const [open, setOpen] = useState(false);
  const [codes, setCodes] = useState<string[] | null>(null);
  const client = useQueryClient();
  const { t } = useTranslation('account');
  const setup = start.data;

  return (
    <FormDialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (next) start.mutate();
      }}
      trigger={trigger}
      className="sm:max-w-md"
      title={t('totp.setupTitle')}
      description={codes ? t('totp.setupDone') : t('totp.scan')}
      write={[start, confirm]}
      submit={t('totp.turnOn')}
      submitDisabled={!setup}
      onClose={() => {
        if (codes) void client.invalidateQueries({ queryKey: KEYS.me });
        setCodes(null);
      }}
      result={codes && <RecoveryCodes codes={codes} />}
      onSubmit={(data) =>
        confirm.mutate(text(data, 'code'), {
          onSuccess: (res) => (setCodes(res.recovery_codes), toast.success(t('totp.on'))),
        })
      }
    >
      <FieldGroup>
        {setup ? (
          <img
            src={`data:image/png;base64,${setup.qr_png}`}
            alt={t('totp.qr')}
            className="size-48 justify-self-center rounded-md border bg-white p-2"
          />
        ) : (
          <Skeleton className="size-48 justify-self-center" />
        )}
        {setup && (
          <Field>
            <FieldLabel>{t('totp.key')}</FieldLabel>
            <SecretValue secret={setup.secret} />
          </Field>
        )}
        <Field>
          <FieldLabel htmlFor="totp-code">{t('totp.code')}</FieldLabel>
          <Input
            id="totp-code"
            name="code"
            inputMode="numeric"
            autoComplete="one-time-code"
            pattern="[0-9 ]{6,7}"
            required
          />
          <FieldDescription>{t('totp.codeHint')}</FieldDescription>
        </Field>
      </FieldGroup>
    </FormDialog>
  );
}
