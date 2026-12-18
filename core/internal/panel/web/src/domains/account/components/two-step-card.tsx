import { useTranslation } from 'react-i18next';
import { Smartphone } from 'lucide-react';
import { useState } from 'react';

import type { MySignIn } from '@/shared/api/types';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';

import { DisableTotpDialog, RenewCodesDialog } from './totp-dialogs';
import { TotpSetupDialog } from './totp-setup-dialog';

type Dialog = 'disable' | 'renew' | null;

/** The authenticator app and its recovery codes. */
export function TwoStepCard({ mine }: { mine: MySignIn }) {
  const [dialog, setDialog] = useState<Dialog>(null);
  const { t } = useTranslation('account');
  const opener = (d: Exclude<Dialog, null>) => (open: boolean) => setDialog(open ? d : null);

  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          {t('twoStep.title')}
          {mine.required && <Badge variant="secondary">{t('twoStep.required')}</Badge>}
        </CardTitle>
        <CardDescription>{t('twoStep.description')}</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        <div className="flex items-center gap-3 rounded-md border px-3 py-2">
          <Smartphone className="size-4 text-muted-foreground" />
          <div className="grid min-w-0 flex-1 leading-tight">
            <span className="text-sm">{t('twoStep.app')}</span>
            <span className="text-xs text-muted-foreground">
              {mine.totp
                ? t('twoStep.on', { count: mine.recovery_codes_left, total: 10 })
                : t('twoStep.off')}
            </span>
          </div>
          {mine.totp && (
            <>
              <Button variant="ghost" size="sm" onClick={() => setDialog('renew')}>
                {t('twoStep.newCodes')}
              </Button>
              <Button variant="ghost" size="sm" onClick={() => setDialog('disable')}>
                {t('twoStep.turnOff')}
              </Button>
            </>
          )}
          {/* Stays mounted once the app is on, so the recovery codes stay until Done. */}
          <TotpSetupDialog
            trigger={
              !mine.totp && (
                <Button variant="outline" size="sm">
                  {t('twoStep.setUp')}
                </Button>
              )
            }
          />
        </div>
      </CardContent>
      <DisableTotpDialog open={dialog === 'disable'} onOpenChange={opener('disable')} />
      <RenewCodesDialog open={dialog === 'renew'} onOpenChange={opener('renew')} />
    </Card>
  );
}
