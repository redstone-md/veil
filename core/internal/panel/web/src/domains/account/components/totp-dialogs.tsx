import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { text } from '@/shared/lib/form';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Field, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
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
  const close = () => (onOpenChange(false), disable.reset());
  const { t } = useTranslation(['account', 'common']);
  return (
    <Dialog open={open} onOpenChange={(o) => !o && close()}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>{t('totp.disableTitle')}</DialogTitle>
          <DialogDescription>{t('totp.disableText')}</DialogDescription>
        </DialogHeader>
        <form
          id="totp-disable"
          onSubmit={(e) => {
            e.preventDefault();
            const data = new FormData(e.currentTarget);
            disable.mutate(
              { password: text(data, 'password'), code: text(data, 'code') },
              { onSuccess: () => (toast.success(t('totp.disabled')), close()) },
            );
          }}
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
        </form>
        {disable.error && <FieldError role="alert">{disable.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={close}>
            {t('common:cancel')}
          </Button>
          <Button
            type="submit"
            form="totp-disable"
            variant="destructive"
            disabled={disable.isPending}
          >
            {t('twoStep.turnOff')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** Replaces every recovery code with new ones, shown once. */
export function RenewCodesDialog({ open, onOpenChange }: Props) {
  const renew = useRenewRecoveryCodes({ inline: true });
  const [codes, setCodes] = useState<string[] | null>(null);
  const close = () => (onOpenChange(false), setCodes(null), renew.reset());
  const { t } = useTranslation(['account', 'common']);
  return (
    <Dialog open={open} onOpenChange={(o) => !o && close()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('twoStep.newCodes')}</DialogTitle>
          <DialogDescription>{t('totp.renewText')}</DialogDescription>
        </DialogHeader>
        {codes ? (
          <RecoveryCodes codes={codes} />
        ) : (
          <form
            id="totp-renew"
            onSubmit={(e) => {
              e.preventDefault();
              renew.mutate(text(new FormData(e.currentTarget), 'code'), {
                onSuccess: (res) => setCodes(res.recovery_codes),
              });
            }}
          >
            <CodeField />
          </form>
        )}
        {renew.error && <FieldError role="alert">{renew.error.message}</FieldError>}
        <DialogFooter>
          {codes ? (
            <Button onClick={close}>{t('common:done')}</Button>
          ) : (
            <>
              <Button variant="outline" onClick={close}>
                {t('common:cancel')}
              </Button>
              <Button type="submit" form="totp-renew" disabled={renew.isPending}>
                {t('totp.renew')}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
