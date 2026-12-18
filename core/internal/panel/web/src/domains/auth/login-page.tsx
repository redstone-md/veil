import { KeyRound, LogIn } from 'lucide-react';
import { useState } from 'react';
import { Trans, useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';

import { ApiError, wordsOrCode } from '@/shared/api/client';
import { LanguageMenu } from '@/shared/components/language-menu';
import { VeilMark } from '@/shared/components/veil-mark';
import { i18n } from '@/shared/i18n';
import { text } from '@/shared/lib/form';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Field, FieldError, FieldGroup, FieldLabel, FieldSeparator } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useLogin, useOidcSignIn, usePasskeySignIn, useSignInMethods } from './api';
import { SecondStep, type SecondStepFactors } from './second-step';

function errorText(error: Error): string {
  return error instanceof ApiError && error.status === 401
    ? i18n.t('auth:wrongPassword')
    : error.message;
}

/** The only page a signed-out browser sees: a password, a passkey or the OIDC provider. */
export function LoginPage() {
  const [factors, setFactors] = useState<SecondStepFactors | null>(null);
  return (
    <main className="grid min-h-svh place-items-center bg-background p-6">
      <div className="flex w-full max-w-sm flex-col gap-6">
        <div className="relative flex items-center justify-center gap-2.5 text-lg font-semibold">
          <VeilMark className="h-6 w-auto" />
          Veil
          <div className="absolute right-0">
            <LanguageMenu />
          </div>
        </div>
        <Card>
          {factors ? (
            <SecondStep factors={factors} onRestart={() => setFactors(null)} />
          ) : (
            <FirstStep onSecondStep={setFactors} />
          )}
        </Card>
      </div>
    </main>
  );
}

function FirstStep({ onSecondStep }: { onSecondStep: (f: SecondStepFactors) => void }) {
  const methods = useSignInMethods().data;
  const login = useLogin();
  const passkey = usePasskeySignIn();
  const oidc = useOidcSignIn();
  const [params] = useSearchParams();
  // An OIDC sign-in that failed comes back with its reason in the URL.
  const returned = params.get('error');
  const { t } = useTranslation('auth');
  const password = methods?.password ?? true;
  const others = methods && (methods.passkey || methods.oidc);
  const other = passkey.error ?? oidc.error;
  const error = login.error
    ? errorText(login.error)
    : (other?.message ?? (returned && wordsOrCode(returned)));

  return (
    <>
      <CardHeader>
        <CardTitle className="text-xl">{t('signIn')}</CardTitle>
        <CardDescription>
          {password ? (
            <Trans
              t={t}
              i18nKey="useAccount"
              components={{ code: <code className="font-mono text-xs" /> }}
            />
          ) : (
            t('passwordOff')
          )}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <FieldGroup>
          {password && (
            <form
              onSubmit={(event) => {
                event.preventDefault();
                const data = new FormData(event.currentTarget);
                login.mutate(
                  { username: text(data, 'username'), password: text(data, 'password') },
                  { onSuccess: (answer) => answer?.next === '2fa' && onSecondStep(answer) },
                );
              }}
            >
              <FieldGroup>
                <Field>
                  <FieldLabel htmlFor="username">{t('username')}</FieldLabel>
                  <Input
                    id="username"
                    name="username"
                    autoComplete="username webauthn"
                    autoFocus
                    required
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="password">{t('password')}</FieldLabel>
                  <Input
                    id="password"
                    name="password"
                    type="password"
                    autoComplete="current-password"
                    required
                  />
                </Field>
                <Button type="submit" disabled={login.isPending}>
                  {login.isPending ? t('signingIn') : t('signIn')}
                </Button>
              </FieldGroup>
            </form>
          )}
          {password && others && <FieldSeparator>{t('or')}</FieldSeparator>}
          {methods?.passkey && (
            <Button variant="outline" disabled={passkey.isPending} onClick={() => passkey.mutate()}>
              <KeyRound />
              {t('withPasskey')}
            </Button>
          )}
          {methods?.oidc && (
            <Button variant="outline" disabled={oidc.isPending} onClick={() => oidc.mutate()}>
              <LogIn />
              {t('withOidc', { name: methods.oidc.name })}
            </Button>
          )}
          {error && <FieldError role="alert">{error}</FieldError>}
        </FieldGroup>
      </CardContent>
    </>
  );
}
