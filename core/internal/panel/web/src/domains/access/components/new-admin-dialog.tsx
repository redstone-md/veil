import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import { SecretOnce } from '@/shared/components/secret-once';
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

import { useCreateAdmin } from '../api';
import { type Access, accessBody, AccessFields, useStartAccess } from './access-fields';

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

/** Adds an admin; without a password the panel makes a one-time one and shows it here once. */
export function NewAdminDialog({ open, onOpenChange }: Props) {
  const create = useCreateAdmin({ inline: true });
  const start = useStartAccess();
  const { t } = useTranslation(['access', 'common']);
  const [access, setAccess] = useState<Access | null>(null);
  const [issued, setIssued] = useState<{ username: string; password: string } | null>(null);
  const close = () => {
    onOpenChange(false);
    setIssued(null);
    setAccess(null);
    create.reset();
  };

  return (
    <Dialog open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('admins.add')}</DialogTitle>
          <DialogDescription>{t('newAdmin.description')}</DialogDescription>
        </DialogHeader>
        {issued ? (
          <SecretOnce
            title={t('newAdmin.oneTimePassword', { name: issued.username })}
            secret={issued.password}
          />
        ) : (
          <form
            id="new-admin"
            onSubmit={(e) => {
              e.preventDefault();
              const data = new FormData(e.currentTarget);
              const username = text(data, 'username').trim();
              const password = text(data, 'password');
              create.mutate(
                { username, ...accessBody(access ?? start), ...(password ? { password } : {}) },
                {
                  onSuccess: (res) => {
                    if (res.password) setIssued({ username, password: res.password });
                    else {
                      toast.success(t('newAdmin.added', { name: username }));
                      close();
                    }
                  },
                },
              );
            }}
          >
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="admin-username">{t('newAdmin.username')}</FieldLabel>
                <Input
                  id="admin-username"
                  name="username"
                  required
                  maxLength={64}
                  pattern="[A-Za-z0-9][A-Za-z0-9._@\-]*"
                  autoComplete="off"
                  autoFocus
                />
              </Field>
              <AccessFields value={access ?? start} onChange={setAccess} />
              <Field>
                <FieldLabel htmlFor="admin-password">{t('newAdmin.password')}</FieldLabel>
                <Input
                  id="admin-password"
                  name="password"
                  type="password"
                  minLength={8}
                  autoComplete="new-password"
                />
                <FieldDescription>{t('newAdmin.passwordHint')}</FieldDescription>
              </Field>
            </FieldGroup>
          </form>
        )}
        {create.error && <FieldError role="alert">{create.error.message}</FieldError>}
        <DialogFooter>
          {issued ? (
            <Button onClick={close}>{t('common:done')}</Button>
          ) : (
            <>
              <Button variant="outline" onClick={close}>
                {t('common:cancel')}
              </Button>
              <Button type="submit" form="new-admin" disabled={create.isPending}>
                {t('admins.add')}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
