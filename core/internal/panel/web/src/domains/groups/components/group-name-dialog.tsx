import { toast } from 'sonner';

import type { Group } from '@/shared/api/types';
import { text } from '@/shared/lib/form';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog';
import { Field, FieldError, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useCreateGroup, useRenameGroup } from '../api';

type Props = { group?: Group; open: boolean; onOpenChange: (open: boolean) => void };

/** Creates a group, or renames the one given. */
export function GroupNameDialog({ group, open, onOpenChange }: Props) {
  const create = useCreateGroup();
  const rename = useRenameGroup();
  const write = group ? rename : create;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>{group ? 'Rename group' : 'New group'}</DialogTitle>
        </DialogHeader>
        <form
          id="group-name"
          onSubmit={(e) => {
            e.preventDefault();
            const name = text(new FormData(e.currentTarget), 'name').trim();
            const done = {
              onSuccess: () => (
                toast.success(group ? 'Renamed' : `${name} created`),
                onOpenChange(false)
              ),
            };
            if (group) rename.mutate({ id: group.id, name }, done);
            else create.mutate(name, done);
          }}
        >
          <Field>
            <FieldLabel htmlFor="group-name-input">Name</FieldLabel>
            <Input
              id="group-name-input"
              name="name"
              required
              maxLength={64}
              autoFocus
              defaultValue={group?.name}
            />
          </Field>
        </form>
        {write.error && <FieldError role="alert">{write.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="submit" form="group-name" disabled={write.isPending}>
            {group ? 'Rename' : 'Create'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
