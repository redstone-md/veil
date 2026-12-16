import { toast } from 'sonner';

import { useMode } from '@/app/mode';
import { useDefaults, useGroups } from '@/domains/groups/api';
import { useUi } from '@/shared/state/ui';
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

import { useCreateUser } from './api';
import { readUserForm, toCreateBody, UserFormFields } from './components/user-form';

/** A new user; their link is ready as soon as the dialog closes. */
export function AddUserDialog() {
  const open = useUi((s) => s.overlay === 'add-user');
  const close = useUi((s) => s.close);
  const fleet = useMode() === 'fleet';
  const groups = useGroups().data ?? [];
  const defaults = useDefaults().data;
  const create = useCreateUser();

  return (
    <Dialog open={open} onOpenChange={(next) => !next && (close(), create.reset())}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Add user</DialogTitle>
          <DialogDescription>
            Limits can change later. Leave a field empty for no limit.
          </DialogDescription>
        </DialogHeader>
        <form
          id="add-user"
          onSubmit={(e) => {
            e.preventDefault();
            create.mutate(toCreateBody(readUserForm(e.currentTarget)), {
              onSuccess: (user) => {
                toast.success(`${user.name} added`);
                close();
              },
            });
          }}
        >
          <UserFormFields
            groups={groups}
            defaultGroup={defaults?.group_id}
            defaultStrategy={defaults?.reset_strategy}
            fleet={fleet}
          />
        </form>
        {create.error && <FieldError role="alert">{create.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={close}>
            Cancel
          </Button>
          <Button type="submit" form="add-user" disabled={create.isPending}>
            {create.isPending ? 'Adding' : 'Add user'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
