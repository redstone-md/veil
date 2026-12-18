import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import { FormDialog } from '@/shared/components/form-dialog';
import { text } from '@/shared/lib/form';
import { Field, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useChangeOwnPassword } from '../api';

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

/** Changes the signed-in admin's password; their other sessions end. */
export function ChangePasswordDialog({ open, onOpenChange }: Props) {
  const change = useChangeOwnPassword({ inline: true });
  const { t } = useTranslation('account');
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      className="sm:max-w-sm"
      title={t('changePassword.title')}
      description={t('changePassword.description')}
      write={change}
      submit={t('changePassword.title')}
      onSubmit={(data, close) =>
        change.mutate(
          { current_password: text(data, 'current'), new_password: text(data, 'next') },
          { onSuccess: () => (toast.success(t('changePassword.done')), close()) },
        )
      }
    >
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="password-current">{t('changePassword.current')}</FieldLabel>
          <Input
            id="password-current"
            name="current"
            type="password"
            required
            autoComplete="current-password"
            autoFocus
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="password-next">{t('changePassword.next')}</FieldLabel>
          <Input
            id="password-next"
            name="next"
            type="password"
            required
            minLength={8}
            autoComplete="new-password"
          />
        </Field>
      </FieldGroup>
    </FormDialog>
  );
}
