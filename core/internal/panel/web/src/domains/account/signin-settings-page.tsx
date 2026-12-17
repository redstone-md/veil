import { useState } from 'react';
import { toast } from 'sonner';

import type { SignInSettings } from '@/shared/api/types';
import { PageTitle } from '@/shared/components/page-title';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';

import { useSaveSignInSettings, useSignInSettings } from './api';
import { type OidcDraft, OidcFields } from './components/oidc-fields';
import { formatRoleMap, parseList, parseRoleMap } from './role-map';

/** How admins sign in to the panel: the second-step policy, passwords and the OIDC provider. */
export function SignInSettingsPage() {
  const settings = useSignInSettings().data;
  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title="Sign-in"
        summary="How admins sign in to this panel. Changes here are recorded in the audit log."
      />
      {settings ? (
        <SignInForm key={JSON.stringify(settings)} initial={settings} />
      ) : (
        <Skeleton className="h-96 max-w-2xl" />
      )}
    </div>
  );
}

function toDraft(s: SignInSettings): OidcDraft {
  return {
    ...s.oidc,
    client_secret: '',
    scopes: s.oidc.scopes.filter((x) => x !== 'openid').join(' '),
    allowed_domains: s.oidc.allowed_domains.join(', '),
    role_map: formatRoleMap(s.oidc.role_map),
  };
}

function SignInForm({ initial }: { initial: SignInSettings }) {
  const save = useSaveSignInSettings();
  const [require2fa, setRequire2fa] = useState(initial.require_2fa);
  const [password, setPassword] = useState(initial.password_login);
  const [oidc, setOidc] = useState(() => toDraft(initial));

  return (
    <form
      className="grid max-w-2xl gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate(
          {
            ...initial,
            require_2fa: require2fa,
            password_login: password,
            oidc: {
              ...oidc,
              scopes: parseList(oidc.scopes),
              allowed_domains: parseList(oidc.allowed_domains),
              role_map: parseRoleMap(oidc.role_map),
            },
          },
          { onSuccess: () => toast.success('Sign-in settings saved') },
        );
      }}
    >
      <Card>
        <CardHeader>
          <CardTitle>Policy</CardTitle>
          <CardDescription>
            API tokens are not affected: they carry their own scopes and expiry.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <FieldGroup>
            <Field orientation="horizontal">
              <Switch id="require-2fa" checked={require2fa} onCheckedChange={setRequire2fa} />
              <div className="grid gap-1">
                <FieldLabel htmlFor="require-2fa">Require two-step verification</FieldLabel>
                <FieldDescription>
                  Admins who sign in with a password must add an authenticator app or a passkey
                  before they can use the panel. Those without one are signed out when you save.
                </FieldDescription>
              </div>
            </Field>
            <Field orientation="horizontal">
              <Switch id="password-login" checked={password} onCheckedChange={setPassword} />
              <div className="grid gap-1">
                <FieldLabel htmlFor="password-login">Allow password sign-in</FieldLabel>
                <FieldDescription>
                  To turn it off, an owner needs a passkey or a linked {oidc.name || 'SSO'} account.
                  On the server,{' '}
                  <code className="font-mono text-xs">veil panel admin allow-password-login</code>{' '}
                  turns it back on.
                </FieldDescription>
              </div>
            </Field>
            {!initial.passkeys_available && (
              <p className="text-sm text-muted-foreground">
                Passkeys are unavailable: the console at{' '}
                <code className="font-mono text-xs">{initial.console_url || 'its address'}</code> is
                not https:// with a domain name or localhost. Set{' '}
                <code className="font-mono text-xs">--ui-url</code> or{' '}
                <code className="font-mono text-xs">--public-url</code>.
              </p>
            )}
          </FieldGroup>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Single sign-on</CardTitle>
          <CardDescription>
            Keycloak, Authentik, Google or any OpenID Connect provider. Admins link their account on
            the Account page, or are created on first sign-in.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <OidcFields value={oidc} onChange={setOidc} redirectUrl={initial.redirect_url} />
        </CardContent>
      </Card>
      {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
      <Button type="submit" className="justify-self-start" disabled={save.isPending}>
        Save
      </Button>
    </form>
  );
}
