import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import type { Admin } from '@/shared/api/types';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { FieldError, FieldGroup } from '@/shared/ui/field';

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
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('accessDialog.title', { name: admin.username })}</DialogTitle>
          <DialogDescription>{t('accessDialog.description')}</DialogDescription>
        </DialogHeader>
        <FieldGroup>
          <AccessFields value={access} onChange={setAccess} />
        </FieldGroup>
        {patch.error && <FieldError role="alert">{patch.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t('common:cancel')}
          </Button>
          <Button
            disabled={patch.isPending}
            onClick={() =>
              patch.mutate(
                { username: admin.username, ...accessBody(access) },
                { onSuccess: () => (toast.success(t('accessDialog.saved')), onOpenChange(false)) },
              )
            }
          >
            {t('common:save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
