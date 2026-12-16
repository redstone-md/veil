import { ApiError } from '@/shared/api/client';
import { VeilMark } from '@/shared/components/veil-mark';
import { text } from '@/shared/lib/form';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Field, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';

import { useLogin } from './api';

function errorText(error: Error): string {
  return error instanceof ApiError && error.status === 401
    ? 'Wrong username or password'
    : error.message;
}

/** The only page a signed-out browser sees. */
export function LoginPage() {
  const login = useLogin();
  return (
    <main className="grid min-h-svh place-items-center bg-background p-6">
      <div className="flex w-full max-w-sm flex-col gap-6">
        <div className="flex items-center gap-2.5 self-center text-lg font-semibold">
          <VeilMark className="h-6 w-auto" />
          Veil
        </div>
        <Card>
          <CardHeader>
            <CardTitle className="text-xl">Sign in</CardTitle>
            <CardDescription>
              Use the admin account made with{' '}
              <code className="font-mono text-xs">veil panel admin create</code>.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <form
              onSubmit={(event) => {
                event.preventDefault();
                const data = new FormData(event.currentTarget);
                login.mutate({
                  username: text(data, 'username'),
                  password: text(data, 'password'),
                });
              }}
            >
              <FieldGroup>
                <Field>
                  <FieldLabel htmlFor="username">Username</FieldLabel>
                  <Input id="username" name="username" autoComplete="username" autoFocus required />
                </Field>
                <Field>
                  <FieldLabel htmlFor="password">Password</FieldLabel>
                  <Input
                    id="password"
                    name="password"
                    type="password"
                    autoComplete="current-password"
                    required
                  />
                </Field>
                {login.error && <FieldError role="alert">{errorText(login.error)}</FieldError>}
                <Button type="submit" disabled={login.isPending}>
                  {login.isPending ? 'Signing in' : 'Sign in'}
                </Button>
              </FieldGroup>
            </form>
          </CardContent>
        </Card>
      </div>
    </main>
  );
}
