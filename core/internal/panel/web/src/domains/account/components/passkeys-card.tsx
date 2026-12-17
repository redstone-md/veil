import { KeyRound } from 'lucide-react';
import { useState } from 'react';
import { toast } from 'sonner';

import type { MySignIn, Passkey } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { useClock } from '@/shared/lib/clock';
import { formatAgo, formatDate } from '@/shared/lib/format';
import { text } from '@/shared/lib/form';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Field, FieldError, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useAddPasskey, useRemovePasskey } from '../api';

/** The admin's passkeys: each signs in alone or confirms a password sign-in. */
export function PasskeysCard({ mine }: { mine: MySignIn }) {
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<Passkey | null>(null);
  const remove = useRemovePasskey();
  const now = useClock((t) => Math.floor(t / 60) * 60);

  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle>Passkeys</CardTitle>
        <CardDescription>
          {mine.passkeys_available
            ? 'Sign in with your fingerprint, face or a security key instead of a password.'
            : 'Passkeys need the console on https:// with a domain name, or on localhost.'}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        {mine.passkeys.length > 0 && (
          <ul className="divide-y rounded-md border">
            {mine.passkeys.map((k) => (
              <li key={k.id} className="flex items-center gap-3 px-3 py-2">
                <KeyRound className="size-4 text-muted-foreground" />
                <div className="grid min-w-0 flex-1 leading-tight">
                  <span className="truncate text-sm">{k.name}</span>
                  <span className="text-xs text-muted-foreground">
                    Added {formatDate(k.created_at)} ·{' '}
                    {k.last_used ? `used ${formatAgo(k.last_used, now)}` : 'never used'}
                  </span>
                </div>
                <Button variant="ghost" size="sm" onClick={() => setRemoving(k)}>
                  Remove
                </Button>
              </li>
            ))}
          </ul>
        )}
        {mine.passkeys_available && (
          <Button variant="outline" className="justify-self-start" onClick={() => setAdding(true)}>
            Add a passkey
          </Button>
        )}
      </CardContent>
      <AddPasskeyDialog open={adding} onOpenChange={setAdding} />
      <Confirm
        open={removing !== null}
        onOpenChange={(o) => !o && setRemoving(null)}
        title={`Remove ${removing?.name ?? 'passkey'}?`}
        description="It can no longer sign in to this panel. Also delete it from the device or password manager that holds it."
        action="Remove"
        onConfirm={() =>
          removing &&
          remove.mutate(removing.id, {
            onSuccess: () => toast.success('Passkey removed'),
            onError: (e) => toast.error(e.message),
          })
        }
      />
    </Card>
  );
}

type DialogProps = { open: boolean; onOpenChange: (open: boolean) => void };

export function AddPasskeyDialog({ open, onOpenChange }: DialogProps) {
  const add = useAddPasskey();
  const close = () => (onOpenChange(false), add.reset());
  return (
    <Dialog open={open} onOpenChange={(o) => !o && close()}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>Add a passkey</DialogTitle>
          <DialogDescription>Your browser asks where to keep it.</DialogDescription>
        </DialogHeader>
        <form
          id="passkey-add"
          onSubmit={(e) => {
            e.preventDefault();
            add.mutate(text(new FormData(e.currentTarget), 'name').trim(), {
              onSuccess: () => (toast.success('Passkey added'), close()),
            });
          }}
        >
          <Field>
            <FieldLabel htmlFor="passkey-name">Name</FieldLabel>
            <Input
              id="passkey-name"
              name="name"
              placeholder="Work laptop"
              maxLength={64}
              autoFocus
              required
            />
          </Field>
        </form>
        {add.error && <FieldError role="alert">{add.error.message}</FieldError>}
        <DialogFooter>
          <Button variant="outline" onClick={close}>
            Cancel
          </Button>
          <Button type="submit" form="passkey-add" disabled={add.isPending}>
            {add.isPending ? 'Waiting for the passkey' : 'Continue'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
