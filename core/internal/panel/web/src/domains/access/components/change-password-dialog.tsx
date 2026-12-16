import { toast } from 'sonner';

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
import { Field, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useChangeOwnPassword } from '../api';

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

/** Changes the signed-in admin's password; their other sessions end. */
export function ChangePasswordDialog({ open, onOpenChange }: Props) {
  const change = useChangeOwnPassword();
  const close = () => {
    onOpenChange(false);
    change.reset();
  };
  return (
    <Dialog open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>Change password</DialogTitle>
          <DialogDescription>Your other browser sessions are signed out.</DialogDescription>
        </DialogHeader>
        <form
          id="change-password"
          onSubmit={(e) => {
            e.preventDefault();
            const data = new FormData(e.currentTarget);
            change.mutate(
              {
                current_password: text(data, 'current'),
                new_password: text(data, 'next'),
              },
              { onSuccess: () => (toast.success('Password changed'), close()) },
            );
          }}
        >
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="password-current">Current password</FieldLabel>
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
              <FieldLabel htmlFor="password-next">New password</FieldLabel>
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
        </form>
        {change.error && <FieldError role="alert">{change.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={close}>
            Cancel
          </Button>
          <Button type="submit" form="change-password" disabled={change.isPending}>
            Change password
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
