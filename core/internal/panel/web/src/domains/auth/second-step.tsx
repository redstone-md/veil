import { useTranslation } from 'react-i18next';
import { KeyRound } from 'lucide-react';

import { text } from '@/shared/lib/form';
import { Button } from '@/shared/ui/button';
import { CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldSeparator,
} from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { usePasskeySignIn, useSecondFactor } from './api';

/** Which second factors the admin who passed the password step has. */
export type SecondStepFactors = { totp: boolean; passkey: boolean };

type Props = { factors: SecondStepFactors; onRestart: () => void };

/** After the password: a code from the authenticator app, a recovery code or a passkey. */
export function SecondStep({ factors, onRestart }: Props) {
  const code = useSecondFactor();
  const passkey = usePasskeySignIn();
  const error = code.error ?? passkey.error;
  const { t } = useTranslation('auth');

  return (
    <>
      <CardHeader>
        <CardTitle className="text-xl">{t('twoStep')}</CardTitle>
        <CardDescription>{factors.totp ? t('enterCode') : t('confirmPasskey')}</CardDescription>
      </CardHeader>
      <CardContent>
        <FieldGroup>
          <form
            onSubmit={(event) => {
              event.preventDefault();
              code.mutate(text(new FormData(event.currentTarget), 'code'));
            }}
          >
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="code">
                  {factors.totp ? t('code') : t('recoveryCode')}
                </FieldLabel>
                <Input
                  id="code"
                  name="code"
                  autoComplete="one-time-code"
                  autoFocus={factors.totp}
                  spellCheck={false}
                  required
                />
                <FieldDescription>
                  {factors.totp ? t('lostPhone') : t('noPasskey')}
                </FieldDescription>
              </Field>
              <Button type="submit" disabled={code.isPending}>
                {code.isPending ? t('checking') : t('continue')}
              </Button>
            </FieldGroup>
          </form>
          {factors.passkey && (
            <>
              <FieldSeparator>{t('or')}</FieldSeparator>
              <Button
                variant="outline"
                autoFocus={!factors.totp}
                disabled={passkey.isPending}
                onClick={() => passkey.mutate()}
              >
                <KeyRound />
                {t('usePasskey')}
              </Button>
            </>
          )}
          {error && <FieldError role="alert">{error.message}</FieldError>}
          <Button variant="link" className="justify-self-center" onClick={onRestart}>
            {t('startOver')}
          </Button>
        </FieldGroup>
      </CardContent>
    </>
  );
}
