import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { toast } from 'sonner';

import { KEYS } from '@/shared/api/keys';
import { CopyButton } from '@/shared/components/copy-button';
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
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';

import { useConfirmTotp, useStartTotp } from '../api';
import { RecoveryCodes } from './recovery-codes';

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

/**
 * Sets up an authenticator app: a new secret as a QR code, a code from the
 * app to prove it was added, then the recovery codes, shown once.
 */
export function TotpSetupDialog({ open, onOpenChange }: Props) {
  const start = useStartTotp({ inline: true });
  const confirm = useConfirmTotp({ inline: true });
  const [codes, setCodes] = useState<string[] | null>(null);
  const client = useQueryClient();
  const { mutate: begin, reset: resetStart } = start;
  const { t } = useTranslation(['account', 'common']);

  // Each opening starts over with a fresh secret; an unconfirmed one never counts.
  useEffect(() => {
    if (open) begin();
  }, [open, begin]);

  const close = () => {
    onOpenChange(false);
    if (codes) void client.invalidateQueries({ queryKey: KEYS.me });
    setCodes(null);
    resetStart();
    confirm.reset();
  };
  const setup = start.data;

  return (
    <Dialog open={open} onOpenChange={(o) => !o && close()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('totp.setupTitle')}</DialogTitle>
          <DialogDescription>{codes ? t('totp.setupDone') : t('totp.scan')}</DialogDescription>
        </DialogHeader>
        {codes ? (
          <RecoveryCodes codes={codes} />
        ) : (
          <form
            id="totp-setup"
            onSubmit={(e) => {
              e.preventDefault();
              confirm.mutate(text(new FormData(e.currentTarget), 'code'), {
                onSuccess: (res) => (setCodes(res.recovery_codes), toast.success(t('totp.on'))),
              });
            }}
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
                  <div className="flex items-center gap-2 rounded-md border bg-muted px-3 py-2">
                    <code className="min-w-0 flex-1 font-mono text-xs break-all">
                      {setup.secret}
                    </code>
                    <CopyButton text={setup.secret} className="h-7" />
                  </div>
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
          </form>
        )}
        {(start.error ?? confirm.error) && (
          <FieldError role="alert">{(start.error ?? confirm.error)?.message}</FieldError>
        )}
        <DialogFooter>
          {codes ? (
            <Button onClick={close}>{t('common:done')}</Button>
          ) : (
            <>
              <Button variant="outline" onClick={close}>
                {t('common:cancel')}
              </Button>
              <Button type="submit" form="totp-setup" disabled={!setup || confirm.isPending}>
                {t('totp.turnOn')}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
