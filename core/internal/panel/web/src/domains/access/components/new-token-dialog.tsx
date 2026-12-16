import { useState } from 'react';

import { CommandBlock } from '@/shared/components/command-block';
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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { useCreateToken } from '../api';
import { SecretOnce } from './secret-once';
import { type ScopeChoice, TokenScopes } from './token-scopes';

const DAY = 86_400;
const EXPIRY = [
  { value: '30', label: '30 days' },
  { value: '90', label: '90 days' },
  { value: '365', label: '1 year' },
  { value: 'never', label: 'Never' },
];

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

/** Issues an API token and shows it once, with a request to try it. */
export function NewTokenDialog({ open, onOpenChange }: Props) {
  const create = useCreateToken();
  const [scope, setScope] = useState<ScopeChoice>({ kind: 'role', role: 'viewer' });
  const [expiry, setExpiry] = useState('90');
  const [issued, setIssued] = useState<{ name: string; secret: string } | null>(null);
  const close = () => {
    onOpenChange(false);
    setIssued(null);
    create.reset();
  };

  return (
    <Dialog open={open} onOpenChange={(o) => (o ? onOpenChange(true) : close())}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>New API token</DialogTitle>
          <DialogDescription>
            For programs that call the panel API, such as a shop or monitoring.
          </DialogDescription>
        </DialogHeader>
        {issued ? (
          <div className="grid gap-3">
            <SecretOnce title={`Token “${issued.name}” created`} secret={issued.secret} />
            <CommandBlock
              shell="try it"
              command={`curl -H 'Authorization: Bearer ${issued.secret}' ${location.origin}/api/me`}
            />
          </div>
        ) : (
          <form
            id="new-token"
            onSubmit={(e) => {
              e.preventDefault();
              const name = text(new FormData(e.currentTarget), 'name').trim();
              const access =
                scope.kind === 'role' ? { role: scope.role } : { scopes: scope.scopes };
              const expires_at =
                expiry === 'never'
                  ? undefined
                  : Math.floor(Date.now() / 1000) + Number(expiry) * DAY;
              create.mutate(
                { name, ...access, ...(expires_at ? { expires_at } : {}) },
                { onSuccess: (res) => setIssued({ name, secret: res.secret }) },
              );
            }}
          >
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="token-name">Name</FieldLabel>
                <Input
                  id="token-name"
                  name="name"
                  required
                  maxLength={64}
                  autoComplete="off"
                  autoFocus
                />
              </Field>
              <TokenScopes value={scope} onChange={setScope} />
              <Field>
                <FieldLabel htmlFor="token-expiry">Expires</FieldLabel>
                <Select value={expiry} onValueChange={setExpiry}>
                  <SelectTrigger id="token-expiry" className="w-40">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {EXPIRY.map((o) => (
                      <SelectItem key={o.value} value={o.value}>
                        {o.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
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
              <Button
                type="submit"
                form="new-token"
                disabled={
                  create.isPending || (scope.kind === 'scopes' && scope.scopes.length === 0)
                }
              >
                Create token
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
