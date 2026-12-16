import { useState } from 'react';
import { toast } from 'sonner';

import type { Role } from '@/shared/api/types';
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
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useCreateAdmin } from '../api';
import { RoleSelect } from './role-select';
import { SecretOnce } from './secret-once';

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

/** Adds an admin; without a password the panel makes a one-time one and shows it here once. */
export function NewAdminDialog({ open, onOpenChange }: Props) {
  const create = useCreateAdmin();
  const [role, setRole] = useState<Role>('operator');
  const [issued, setIssued] = useState<{ username: string; password: string } | null>(null);
  const close = () => {
    onOpenChange(false);
    setIssued(null);
    create.reset();
  };

  return (
    <Dialog open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Add admin</DialogTitle>
          <DialogDescription>
            They sign in at this panel with the username and password.
          </DialogDescription>
        </DialogHeader>
        {issued ? (
          <SecretOnce title={`One-time password for ${issued.username}`} secret={issued.password} />
        ) : (
          <form
            id="new-admin"
            onSubmit={(e) => {
              e.preventDefault();
              const data = new FormData(e.currentTarget);
              const username = text(data, 'username').trim();
              const password = text(data, 'password');
              create.mutate(
                { username, role, ...(password ? { password } : {}) },
                {
                  onSuccess: (res) => {
                    if (res.password) setIssued({ username, password: res.password });
                    else {
                      toast.success(`${username} added`);
                      close();
                    }
                  },
                },
              );
            }}
          >
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="admin-username">Username</FieldLabel>
                <Input
                  id="admin-username"
                  name="username"
                  required
                  maxLength={64}
                  pattern="[A-Za-z0-9][A-Za-z0-9._@\-]*"
                  autoComplete="off"
                  autoFocus
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="admin-role">Role</FieldLabel>
                <RoleSelect id="admin-role" value={role} onValueChange={setRole} />
              </Field>
              <Field>
                <FieldLabel htmlFor="admin-password">Password</FieldLabel>
                <Input
                  id="admin-password"
                  name="password"
                  type="password"
                  minLength={8}
                  autoComplete="new-password"
                />
                <FieldDescription>
                  Leave empty to get a one-time password to hand over.
                </FieldDescription>
              </Field>
            </FieldGroup>
          </form>
        )}
        {create.error && <FieldError role="alert">{create.error.message}</FieldError>}
        <DialogFooter>
          {issued ? (
            <Button onClick={close}>Done</Button>
          ) : (
            <>
              <Button variant="outline" onClick={close}>
                Cancel
              </Button>
              <Button type="submit" form="new-admin" disabled={create.isPending}>
                Add admin
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
