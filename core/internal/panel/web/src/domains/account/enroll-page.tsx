import { useTranslation } from 'react-i18next';
import { KeyRound, Smartphone } from 'lucide-react';
import { useState } from 'react';

import { useLogout } from '@/domains/auth/api';
import { VeilMark } from '@/shared/components/veil-mark';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';

import { useMySignIn } from './api';
import { AddPasskeyDialog } from './components/passkeys-card';
import { TotpSetupDialog } from './components/totp-setup-dialog';

/**
 * What an admin without a second factor sees when the panel requires one:
 * their session can only add a factor or sign out until they do.
 */
export function EnrollPage() {
  const mine = useMySignIn().data;
  const logout = useLogout();
  const { t } = useTranslation('account');
  const [dialog, setDialog] = useState<'totp' | 'passkey' | null>(null);

  return (
    <main className="grid min-h-svh place-items-center bg-background p-6">
      <div className="flex w-full max-w-sm flex-col gap-6">
        <div className="flex items-center gap-2.5 self-center text-lg font-semibold">
          <VeilMark className="h-6 w-auto" />
          Veil
        </div>
        <Card>
          <CardHeader>
            <CardTitle className="text-xl">{t('enroll.title')}</CardTitle>
            <CardDescription>{t('enroll.description')}</CardDescription>
          </CardHeader>
          <CardContent className="grid gap-3">
            <Button onClick={() => setDialog('totp')}>
              <Smartphone />
              {t('enroll.app')}
            </Button>
            {mine?.passkeys_available && (
              <Button variant="outline" onClick={() => setDialog('passkey')}>
                <KeyRound />
                {t('enroll.passkey')}
              </Button>
            )}
            <Button variant="link" onClick={() => logout.mutate()}>
              {t('enroll.signOut')}
            </Button>
          </CardContent>
        </Card>
      </div>
      <TotpSetupDialog
        open={dialog === 'totp'}
        onOpenChange={(o) => setDialog(o ? 'totp' : null)}
      />
      <AddPasskeyDialog
        open={dialog === 'passkey'}
        onOpenChange={(o) => setDialog(o ? 'passkey' : null)}
      />
    </main>
  );
}
