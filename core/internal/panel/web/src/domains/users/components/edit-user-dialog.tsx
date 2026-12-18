import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import type { Group, User } from '@/shared/api/types';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { FieldError } from '@/shared/ui/field';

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
  // Closing forgets the last attempt, so the next opening starts clean.
  const openChange = (next: boolean) => {
    if (!next) patch.reset();
    onOpenChange(next);
  };
  return (
    <Dialog open={open} onOpenChange={openChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="font-mono">{user.name}</DialogTitle>
          <DialogDescription>{t('edit.description')}</DialogDescription>
        </DialogHeader>
        <form
          id="edit-user"
          onSubmit={(e) => {
            e.preventDefault();
            patch.mutate(
              { id: user.id, ...toPatchBody(readUserForm(e.currentTarget), fleet) },
              {
                onSuccess: () => {
                  toast.success(t('common:saved'));
                  openChange(false);
                },
              },
            );
          }}
        >
          <UserFormFields
            user={user}
            groups={groups.filter((g) => g.workspace === user.workspace)}
            fleet={fleet}
          />
        </form>
        {patch.error && <FieldError role="alert">{patch.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => openChange(false)}>
            {t('common:cancel')}
          </Button>
          <Button type="submit" form="edit-user" disabled={patch.isPending}>
            {t('common:save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
