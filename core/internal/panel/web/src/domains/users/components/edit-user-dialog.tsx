import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import type { Group, User } from '@/shared/api/types';
import { FormDialog } from '@/shared/components/form-dialog';

import { usePatchUser } from '../api';
import { readUserForm, toPatchBody, UserFormFields } from './user-form';

type Props = {
  user: User;
  groups: Group[];
  fleet: boolean;
  open: boolean;
  onOpenChange: (open: boolean) => void;
};

/** Changes a user's limits and groups. */
export function EditUserDialog({ user, groups, fleet, open, onOpenChange }: Props) {
  const { t } = useTranslation(['users', 'common']);
  const patch = usePatchUser({ inline: true });
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      className="sm:max-w-lg"
      title={<span className="font-mono">{user.name}</span>}
      description={t('edit.description')}
      write={patch}
      submit={t('common:save')}
      onSubmit={(data, close) =>
        patch.mutate(
          { id: user.id, ...toPatchBody(readUserForm(data), fleet) },
          { onSuccess: () => (toast.success(t('common:saved')), close()) },
        )
      }
    >
      <UserFormFields
        user={user}
        groups={groups.filter((g) => g.workspace === user.workspace)}
        fleet={fleet}
      />
    </FormDialog>
  );
}
