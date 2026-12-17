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

  return (
    <>
      <CardHeader>
        <CardTitle className="text-xl">Two-step verification</CardTitle>
        <CardDescription>
          {factors.totp
            ? 'Enter the code from your authenticator app.'
            : 'Confirm the sign-in with your passkey.'}
        </CardDescription>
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
                <FieldLabel htmlFor="code">{factors.totp ? 'Code' : 'Recovery code'}</FieldLabel>
                <Input
                  id="code"
                  name="code"
                  autoComplete="one-time-code"
                  autoFocus={factors.totp}
                  spellCheck={false}
                  required
                />
                <FieldDescription>
                  {factors.totp
                    ? 'Lost your phone? Enter one of your recovery codes instead.'
                    : 'Without your passkey, enter one of your recovery codes.'}
                </FieldDescription>
              </Field>
              <Button type="submit" disabled={code.isPending}>
                {code.isPending ? 'Checking' : 'Continue'}
              </Button>
            </FieldGroup>
          </form>
          {factors.passkey && (
            <>
              <FieldSeparator>or</FieldSeparator>
              <Button
                variant="outline"
                autoFocus={!factors.totp}
                disabled={passkey.isPending}
                onClick={() => passkey.mutate()}
              >
                <KeyRound />
                Use a passkey
              </Button>
            </>
          )}
          {error && <FieldError role="alert">{error.message}</FieldError>}
          <Button variant="link" className="justify-self-center" onClick={onRestart}>
            Start over
          </Button>
        </FieldGroup>
      </CardContent>
    </>
  );
}
