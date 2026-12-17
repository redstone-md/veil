import { useState } from 'react';
import { useSearchParams } from 'react-router';

import { useMe } from '@/domains/access/api';
import { ChangePasswordDialog } from '@/domains/access/components/change-password-dialog';
import { reason } from '@/shared/api/client';
import { PageTitle } from '@/shared/components/page-title';
import { Alert, AlertDescription } from '@/shared/ui/alert';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Skeleton } from '@/shared/ui/skeleton';

import { useMySignIn } from './api';
import { LinkedAccountsCard } from './components/linked-accounts-card';
import { PasskeysCard } from './components/passkeys-card';
import { TwoStepCard } from './components/two-step-card';

/** The signed-in admin's own password, second factors, passkeys and linked accounts. */
export function AccountPage() {
  const me = useMe().data;
  const mine = useMySignIn().data;
  const [changing, setChanging] = useState(false);
  // Linking an OIDC account comes back here, with the reason when it failed.
  const [params] = useSearchParams();
  const returned = params.get('error');

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title="Account"
        summary={`How ${me?.username ?? 'you'} signs in. Changes here need a sign-in within the last 15 minutes.`}
      />
      {returned && (
        <Alert variant="destructive" className="max-w-xl">
          <AlertDescription>{reason(returned)}</AlertDescription>
        </Alert>
      )}
      <Card className="max-w-xl">
        <CardHeader>
          <CardTitle>Password</CardTitle>
          <CardDescription>Changing it signs out your other browser sessions.</CardDescription>
        </CardHeader>
        <CardContent>
          <Button variant="outline" onClick={() => setChanging(true)}>
            Change password
          </Button>
        </CardContent>
      </Card>
      {!mine ? (
        <Skeleton className="h-48 max-w-xl" />
      ) : (
        <>
          <TwoStepCard mine={mine} />
          <PasskeysCard mine={mine} />
          {mine.oidc_name && <LinkedAccountsCard mine={mine} name={mine.oidc_name} />}
        </>
      )}
      <ChangePasswordDialog open={changing} onOpenChange={setChanging} />
    </div>
  );
}
