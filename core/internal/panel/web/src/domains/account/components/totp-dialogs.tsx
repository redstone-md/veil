import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { FormDialog } from '@/shared/components/form-dialog';
import { text } from '@/shared/lib/form';
import { Field, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useDisableTotp, useRenewRecoveryCodes } from '../api';
import { RecoveryCodes } from './recovery-codes';

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

function CodeField() {
  const { t } = useTranslation('account');
  return (
    <Field>
      <FieldLabel htmlFor="totp-current">{t('totp.code')}</FieldLabel>
      <Input
        id="totp-current"
        name="code"
        inputMode="numeric"
        autoComplete="one-time-code"
        required
      />
    </Field>
  );
}

/** Turns the authenticator app off; it takes the password and a current code. */
export function DisableTotpDialog({ open, onOpenChange }: Props) {
  const disable = useDisableTotp({ inline: true });
  const { t } = useTranslation('account');
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      className="sm:max-w-sm"
      title={t('totp.disableTitle')}
      description={t('totp.disableText')}
      write={disable}
      submit={t('twoStep.turnOff')}
      destructive
      onSubmit={(data, close) =>
        disable.mutate(
          { password: text(data, 'password'), code: text(data, 'code') },
          { onSuccess: () => (toast.success(t('totp.disabled')), close()) },
        )
      }
    >
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="totp-password">{t('page.password')}</FieldLabel>
          <Input
            id="totp-password"
            name="password"
            type="password"
            autoComplete="current-password"
            autoFocus
            required
          />
        </Field>
        <CodeField />
      </FieldGroup>
    </FormDialog>
  );
}

/** Replaces every recovery code with new ones, shown once. */
export function RenewCodesDialog({ open, onOpenChange }: Props) {
  const renew = useRenewRecoveryCodes({ inline: true });
  const [codes, setCodes] = useState<string[] | null>(null);
  const { t } = useTranslation('account');
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      className="sm:max-w-md"
      title={t('twoStep.newCodes')}
      description={t('totp.renewText')}
      write={renew}
      submit={t('totp.renew')}
      onClose={() => setCodes(null)}
      result={codes && <RecoveryCodes codes={codes} />}
      onSubmit={(data) =>
        renew.mutate(text(data, 'code'), { onSuccess: (res) => setCodes(res.recovery_codes) })
      }
    >
      <CodeField />
    </FormDialog>
  );
}
