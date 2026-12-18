import { useState } from 'react';
import { Trans, useTranslation } from 'react-i18next';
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
  const { t } = useTranslation('account');
  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle title={t('signIn.title')} summary={t('signIn.summary')} />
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
  const save = useSaveSignInSettings({ inline: true });
  const [require2fa, setRequire2fa] = useState(initial.require_2fa);
  const [password, setPassword] = useState(initial.password_login);
  const [oidc, setOidc] = useState(() => toDraft(initial));
  const { t } = useTranslation(['account', 'common']);
  const code = <code className="font-mono text-xs" />;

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
          { onSuccess: () => toast.success(t('signIn.saved')) },
        );
      }}
    >
      <Card>
        <CardHeader>
          <CardTitle>{t('signIn.policy')}</CardTitle>
          <CardDescription>{t('signIn.policyHint')}</CardDescription>
        </CardHeader>
        <CardContent>
          <FieldGroup>
            <Field orientation="horizontal">
              <Switch id="require-2fa" checked={require2fa} onCheckedChange={setRequire2fa} />
              <div className="grid gap-1">
                <FieldLabel htmlFor="require-2fa">{t('signIn.require2fa')}</FieldLabel>
                <FieldDescription>{t('signIn.require2faHint')}</FieldDescription>
              </div>
            </Field>
            <Field orientation="horizontal">
              <Switch id="password-login" checked={password} onCheckedChange={setPassword} />
              <div className="grid gap-1">
                <FieldLabel htmlFor="password-login">{t('signIn.password')}</FieldLabel>
                <FieldDescription>
                  <Trans
                    t={t}
                    i18nKey="signIn.passwordHint"
                    values={{ name: oidc.name || 'SSO' }}
                    components={{ code }}
                  />
                </FieldDescription>
              </div>
            </Field>
            {!initial.passkeys_available && (
              <p className="text-sm text-muted-foreground">
                <Trans
                  t={t}
                  i18nKey="signIn.noPasskeys"
                  values={{ url: initial.console_url || t('signIn.itsAddress') }}
                  components={{ code }}
                />
              </p>
            )}
          </FieldGroup>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>{t('signIn.sso')}</CardTitle>
          <CardDescription>{t('signIn.ssoHint')}</CardDescription>
        </CardHeader>
        <CardContent>
          <OidcFields value={oidc} onChange={setOidc} redirectUrl={initial.redirect_url} />
        </CardContent>
      </Card>
      {save.error && <FieldError role="alert">{save.error.message}</FieldError>}
      <Button type="submit" className="justify-self-start" disabled={save.isPending}>
        {t('common:save')}
      </Button>
    </form>
  );
}
