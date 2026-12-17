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
  return (
    <Field>
      <FieldLabel htmlFor="totp-current">Code from the app</FieldLabel>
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
  const disable = useDisableTotp();
  const close = () => (onOpenChange(false), disable.reset());
  return (
    <Dialog open={open} onOpenChange={(o) => !o && close()}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>Turn off the authenticator app</DialogTitle>
          <DialogDescription>Your recovery codes stop working too.</DialogDescription>
        </DialogHeader>
        <form
          id="totp-disable"
          onSubmit={(e) => {
            e.preventDefault();
            const data = new FormData(e.currentTarget);
            disable.mutate(
              { password: text(data, 'password'), code: text(data, 'code') },
              { onSuccess: () => (toast.success('Authenticator app turned off'), close()) },
            );
          }}
        >
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="totp-password">Password</FieldLabel>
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
            Cancel
          </Button>
          <Button
            type="submit"
            form="totp-disable"
            variant="destructive"
            disabled={disable.isPending}
          >
            Turn off
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** Replaces every recovery code with new ones, shown once. */
export function RenewCodesDialog({ open, onOpenChange }: Props) {
  const renew = useRenewRecoveryCodes();
  const [codes, setCodes] = useState<string[] | null>(null);
  const close = () => (onOpenChange(false), setCodes(null), renew.reset());
  return (
    <Dialog open={open} onOpenChange={(o) => !o && close()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New recovery codes</DialogTitle>
          <DialogDescription>Your old recovery codes stop working.</DialogDescription>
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
            <Button onClick={close}>Done</Button>
          ) : (
            <>
              <Button variant="outline" onClick={close}>
                Cancel
              </Button>
              <Button type="submit" form="totp-renew" disabled={renew.isPending}>
                Make new codes
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
