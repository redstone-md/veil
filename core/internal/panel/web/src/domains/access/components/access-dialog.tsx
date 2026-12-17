import { useState } from 'react';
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
  const patch = usePatchAdmin();
  const [access, setAccess] = useState<Access>({
    role: admin.role || 'operator',
    grants: admin.workspaces,
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Access for {admin.username}</DialogTitle>
          <DialogDescription>
            Saving signs them out, so the new access applies at once.
          </DialogDescription>
        </DialogHeader>
        <FieldGroup>
          <AccessFields value={access} onChange={setAccess} />
        </FieldGroup>
        {patch.error && <FieldError role="alert">{patch.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button
            disabled={patch.isPending}
            onClick={() =>
              patch.mutate(
                { username: admin.username, ...accessBody(access) },
                { onSuccess: () => (toast.success('Access saved'), onOpenChange(false)) },
              )
            }
          >
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
