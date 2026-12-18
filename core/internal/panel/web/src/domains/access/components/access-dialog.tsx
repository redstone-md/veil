import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import type { Admin } from '@/shared/api/types';
import { FormDialog } from '@/shared/components/form-dialog';
import { FieldGroup } from '@/shared/ui/field';

import { usePatchAdmin } from '../api';
import { type Access, accessBody, AccessFields } from './access-fields';

type Props = { admin: Admin; open: boolean; onOpenChange: (open: boolean) => void };

/** Changes an admin between a panel-wide role and roles in workspaces. */
export function AccessDialog({ admin, open, onOpenChange }: Props) {
  const patch = usePatchAdmin({ inline: true });
  const { t } = useTranslation(['access', 'common']);
  const [access, setAccess] = useState<Access>({
    role: admin.role || 'operator',
    grants: admin.workspaces,
  });
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      className="sm:max-w-md"
      title={t('accessDialog.title', { name: admin.username })}
      description={t('accessDialog.description')}
      write={patch}
      submit={t('common:save')}
      onSubmit={(_, close) =>
        patch.mutate(
          { username: admin.username, ...accessBody(access) },
          { onSuccess: () => (toast.success(t('accessDialog.saved')), close()) },
        )
      }
    >
      <FieldGroup>
        <AccessFields value={access} onChange={setAccess} />
      </FieldGroup>
    </FormDialog>
  );
}
