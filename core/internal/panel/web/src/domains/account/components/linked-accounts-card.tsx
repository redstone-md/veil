import { useTranslation } from 'react-i18next';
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
  const { t } = useTranslation('account');

  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle>{name}</CardTitle>
        <CardDescription>{t('linked.description', { name })}</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        {mine.identities.length > 0 && (
          <ul className="divide-y rounded-md border">
            {mine.identities.map((i) => (
              <li key={i.id} className="flex items-center gap-3 px-3 py-2">
                <div className="grid min-w-0 flex-1 leading-tight">
                  <span className="truncate text-sm">{i.email || i.issuer}</span>
                  <span className="truncate text-xs text-muted-foreground">
                    {t('linked.when', { date: formatDate(i.created_at), issuer: i.issuer })}
                  </span>
                </div>
                <Button variant="ghost" size="sm" onClick={() => setRemoving(i)}>
                  {t('linked.unlink')}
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
            {t('linked.link', { name })}
          </Button>
        )}
        {link.error && <FieldError role="alert">{link.error.message}</FieldError>}
      </CardContent>
      <Confirm
        open={removing !== null}
        onOpenChange={(o) => !o && setRemoving(null)}
        title={t('linked.unlinkTitle')}
        description={t('linked.unlinkText', { name })}
        action={t('linked.unlink')}
        onConfirm={() =>
          removing &&
          unlink.mutate(removing.id, {
            onSuccess: () => toast.success(t('linked.unlinked')),
            onError: (e) => toast.error(e.message),
          })
        }
      />
    </Card>
  );
}
