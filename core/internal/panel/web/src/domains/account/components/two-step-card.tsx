import { Smartphone } from 'lucide-react';
import { useState } from 'react';

import type { MySignIn } from '@/shared/api/types';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';

import { DisableTotpDialog, RenewCodesDialog } from './totp-dialogs';
import { TotpSetupDialog } from './totp-setup-dialog';

type Dialog = 'setup' | 'disable' | 'renew' | null;

/** The authenticator app and its recovery codes. */
export function TwoStepCard({ mine }: { mine: MySignIn }) {
  const [dialog, setDialog] = useState<Dialog>(null);
  const opener = (d: Exclude<Dialog, null>) => (open: boolean) => setDialog(open ? d : null);

  return (
    <Card className="max-w-xl">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          Two-step verification
          {mine.required && <Badge variant="secondary">Required by the panel</Badge>}
        </CardTitle>
        <CardDescription>
          After your password, the panel asks for a code from your phone or a passkey.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        <div className="flex items-center gap-3 rounded-md border px-3 py-2">
          <Smartphone className="size-4 text-muted-foreground" />
          <div className="grid min-w-0 flex-1 leading-tight">
            <span className="text-sm">Authenticator app</span>
            <span className="text-xs text-muted-foreground">
              {mine.totp ? `On · ${mine.recovery_codes_left} of 10 recovery codes left` : 'Off'}
            </span>
          </div>
          {mine.totp ? (
            <>
              <Button variant="ghost" size="sm" onClick={() => setDialog('renew')}>
                New recovery codes
              </Button>
              <Button variant="ghost" size="sm" onClick={() => setDialog('disable')}>
                Turn off
              </Button>
            </>
          ) : (
            <Button variant="outline" size="sm" onClick={() => setDialog('setup')}>
              Set up
            </Button>
          )}
        </div>
      </CardContent>
      <TotpSetupDialog open={dialog === 'setup'} onOpenChange={opener('setup')} />
      <DisableTotpDialog open={dialog === 'disable'} onOpenChange={opener('disable')} />
      <RenewCodesDialog open={dialog === 'renew'} onOpenChange={opener('renew')} />
    </Card>
  );
}
