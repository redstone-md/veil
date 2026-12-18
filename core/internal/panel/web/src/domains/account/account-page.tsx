import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { useSearchParams } from 'react-router';

import { useMe } from '@/domains/access/api';
import { ChangePasswordDialog } from '@/domains/access/components/change-password-dialog';
import { reason } from '@/shared/api/client';
import { LanguageSelect } from '@/shared/components/language-menu';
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
  const { t } = useTranslation(['account', 'common']);

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title={t('page.title')}
        summary={t('page.summary', { name: me?.username ?? '…' })}
      />
      {returned && (
        <Alert variant="destructive" className="max-w-xl">
          <AlertDescription>{reason(returned)}</AlertDescription>
        </Alert>
      )}
      <Card className="max-w-xl">
        <CardHeader>
          <CardTitle>{t('page.password')}</CardTitle>
          <CardDescription>{t('page.passwordHint')}</CardDescription>
        </CardHeader>
        <CardContent>
          <Button variant="outline" onClick={() => setChanging(true)}>
            {t('page.changePassword')}
          </Button>
        </CardContent>
      </Card>
      <Card className="max-w-xl">
        <CardHeader>
          <CardTitle>{t('page.language')}</CardTitle>
          <CardDescription>{t('page.languageHint')}</CardDescription>
        </CardHeader>
        <CardContent>
          <LanguageSelect id="account-language" />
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
