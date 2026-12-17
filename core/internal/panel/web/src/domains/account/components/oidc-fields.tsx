import { useTranslation } from 'react-i18next';
import { CopyButton } from '@/shared/components/copy-button';
import type { OidcSettings } from '@/shared/api/types';
import { Field, FieldDescription, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Switch } from '@/shared/ui/switch';
import { Textarea } from '@/shared/ui/textarea';

/** The OIDC form as typed: lists and the role map stay text until saved. */
export type OidcDraft = Omit<OidcSettings, 'scopes' | 'allowed_domains' | 'role_map'> & {
  scopes: string;
  allowed_domains: string;
  role_map: string;
};

type Props = {
  value: OidcDraft;
  onChange: (v: OidcDraft) => void;
  redirectUrl: string;
};

/** The provider, the claims the panel reads, and how its groups become roles. */
export function OidcFields({ value: v, onChange, redirectUrl }: Props) {
  const { t } = useTranslation('account');
  const set =
    <K extends keyof OidcDraft>(key: K) =>
    (val: OidcDraft[K]) =>
      onChange({ ...v, [key]: val });
  const input = (
    key:
      | 'name'
      | 'issuer'
      | 'client_id'
      | 'client_secret'
      | 'scopes'
      | 'username_claim'
      | 'allowed_domains'
      | 'groups_claim',
  ) => ({
    id: `oidc-${key}`,
    value: v[key] ?? '',
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => set(key)(e.target.value),
  });

  return (
    <FieldGroup>
      <Field orientation="horizontal">
        <Switch id="oidc-enabled" checked={v.enabled} onCheckedChange={set('enabled')} />
        <FieldLabel htmlFor="oidc-enabled">{t('oidc.enabled')}</FieldLabel>
      </Field>
      <Field>
        <FieldLabel>{t('oidc.redirect')}</FieldLabel>
        <div className="flex items-center gap-2 rounded-md border bg-muted px-3 py-2">
          <code className="min-w-0 flex-1 font-mono text-xs break-all">{redirectUrl}</code>
          <CopyButton text={redirectUrl} className="h-7" />
        </div>
        <FieldDescription>{t('oidc.redirectHint')}</FieldDescription>
      </Field>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="oidc-name">{t('oidc.name')}</FieldLabel>
          <Input placeholder="SSO" maxLength={64} {...input('name')} />
        </Field>
        <Field>
          <FieldLabel htmlFor="oidc-issuer">{t('oidc.issuer')}</FieldLabel>
          <Input placeholder="https://id.example.com/realms/main" {...input('issuer')} />
        </Field>
        <Field>
          <FieldLabel htmlFor="oidc-client_id">{t('oidc.clientId')}</FieldLabel>
          <Input autoComplete="off" {...input('client_id')} />
        </Field>
        <Field>
          <FieldLabel htmlFor="oidc-client_secret">{t('oidc.clientSecret')}</FieldLabel>
          <Input
            type="password"
            autoComplete="new-password"
            placeholder={v.has_client_secret ? t('oidc.secretStored') : ''}
            {...input('client_secret')}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="oidc-scopes">{t('oidc.scopes')}</FieldLabel>
          <Input placeholder="email profile groups" {...input('scopes')} />
        </Field>
        <Field>
          <FieldLabel htmlFor="oidc-username_claim">{t('oidc.usernameClaim')}</FieldLabel>
          <Input placeholder="preferred_username" {...input('username_claim')} />
        </Field>
        <Field>
          <FieldLabel htmlFor="oidc-allowed_domains">{t('oidc.domains')}</FieldLabel>
          <Input placeholder="example.com" {...input('allowed_domains')} />
          <FieldDescription>{t('oidc.domainsHint')}</FieldDescription>
        </Field>
        <Field>
          <FieldLabel htmlFor="oidc-groups_claim">{t('oidc.groupsClaim')}</FieldLabel>
          <Input placeholder="groups" {...input('groups_claim')} />
        </Field>
      </div>
      <Field>
        <FieldLabel htmlFor="oidc-role_map">{t('oidc.roleMap')}</FieldLabel>
        <Textarea
          id="oidc-role_map"
          rows={4}
          className="font-mono text-xs"
          placeholder={'veil-owners: owner\nsupport-eu: operator @ ws_eu'}
          value={v.role_map}
          onChange={(e) => set('role_map')(e.target.value)}
        />
        <FieldDescription>{t('oidc.roleMapHint')}</FieldDescription>
      </Field>
      <Field orientation="horizontal">
        <Switch
          id="oidc-auto_create"
          checked={v.auto_create}
          onCheckedChange={set('auto_create')}
        />
        <FieldLabel htmlFor="oidc-auto_create">{t('oidc.autoCreate')}</FieldLabel>
      </Field>
    </FieldGroup>
  );
}
