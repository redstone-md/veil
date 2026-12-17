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
  const patch = usePatchUser();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle className="font-mono">{user.name}</DialogTitle>
          <DialogDescription>Changes reach the nodes within a few seconds.</DialogDescription>
        </DialogHeader>
        <form
          id="edit-user"
          onSubmit={(e) => {
            e.preventDefault();
            patch.mutate(
              { id: user.id, ...toPatchBody(readUserForm(e.currentTarget), fleet) },
              {
                onSuccess: () => {
                  toast.success('Saved');
                  onOpenChange(false);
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
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="submit" form="edit-user" disabled={patch.isPending}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
