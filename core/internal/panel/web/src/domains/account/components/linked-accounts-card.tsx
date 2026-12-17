import { useState } from 'react';
import { toast } from 'sonner';

import type { Identity, MySignIn } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { formatDate } from '@/shared/lib/format';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { FieldError } from '@/shared/ui/field';

import { useLinkOidc, useUnlinkOidc } from '../api';

/** Accounts at the OIDC provider that sign in as this admin. */
export function LinkedAccountsCard({ mine, name }: { mine: MySignIn; name: string }) {
  const link = useLinkOidc();
  const unlink = useUnlinkOidc();
  const [removing, setRemoving] = useState<Identity | null>(null);

  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle>{name}</CardTitle>
        <CardDescription>
          A linked account signs in as you with “Sign in with {name}”.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        {mine.identities.length > 0 && (
          <ul className="divide-y rounded-md border">
            {mine.identities.map((i) => (
              <li key={i.id} className="flex items-center gap-3 px-3 py-2">
                <div className="grid min-w-0 flex-1 leading-tight">
                  <span className="truncate text-sm">{i.email || i.issuer}</span>
                  <span className="truncate text-xs text-muted-foreground">
                    Linked {formatDate(i.created_at)} · {i.issuer}
                  </span>
                </div>
                <Button variant="ghost" size="sm" onClick={() => setRemoving(i)}>
                  Unlink
                </Button>
              </li>
            ))}
          </ul>
        )}
        {mine.identities.length === 0 && (
          <Button
            variant="outline"
            className="justify-self-start"
            disabled={link.isPending}
            onClick={() => link.mutate()}
          >
            Link your {name} account
          </Button>
        )}
        {link.error && <FieldError role="alert">{link.error.message}</FieldError>}
      </CardContent>
      <Confirm
        open={removing !== null}
        onOpenChange={(o) => !o && setRemoving(null)}
        title="Unlink this account?"
        description={`It can no longer sign in as you with ${name}.`}
        action="Unlink"
        onConfirm={() =>
          removing &&
          unlink.mutate(removing.id, {
            onSuccess: () => toast.success('Account unlinked'),
            onError: (e) => toast.error(e.message),
          })
        }
      />
    </Card>
  );
}
