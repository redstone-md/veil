import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { CommandBlock } from '@/shared/components/command-block';
import { FormDialog } from '@/shared/components/form-dialog';
import { SecretOnce } from '@/shared/components/secret-once';
import { text } from '@/shared/lib/form';
import { Field, FieldGroup, FieldLabel } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';

import { useCreateToken } from '../api';
import { type ScopeChoice, TokenScopes } from './token-scopes';

const DAY = 86_400;
const EXPIRY = ['30', '90', '365', 'never'] as const;

type Props = { open: boolean; onOpenChange: (open: boolean) => void };

/** Issues an API token and shows it once, with a request to try it. */
export function NewTokenDialog({ open, onOpenChange }: Props) {
  const create = useCreateToken({ inline: true });
  const { t } = useTranslation('access', { keyPrefix: 'newToken' });
  const [scope, setScope] = useState<ScopeChoice>({ kind: 'role', role: 'viewer' });
  const [expiry, setExpiry] = useState('90');
  const [issued, setIssued] = useState<{ name: string; secret: string } | null>(null);

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      className="sm:max-w-lg"
      title={t('title')}
      description={t('description')}
      write={create}
      submit={t('create')}
      submitDisabled={scope.kind === 'scopes' && scope.scopes.length === 0}
      onClose={() => setIssued(null)}
      result={
        issued && (
          <div className="grid gap-3">
            <SecretOnce title={t('created', { name: issued.name })} secret={issued.secret} />
            <CommandBlock
              shell={t('tryIt')}
              command={`curl -H 'Authorization: Bearer ${issued.secret}' ${location.origin}/api/me`}
            />
          </div>
        )
      }
      onSubmit={(data) => {
        const name = text(data, 'name').trim();
        const access = scope.kind === 'role' ? { role: scope.role } : { scopes: scope.scopes };
        const expires_at =
          expiry === 'never' ? undefined : Math.floor(Date.now() / 1000) + Number(expiry) * DAY;
        create.mutate(
          { name, ...access, ...(expires_at ? { expires_at } : {}) },
          { onSuccess: (res) => setIssued({ name, secret: res.secret }) },
        );
      }}
    >
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="token-name">{t('name')}</FieldLabel>
          <Input id="token-name" name="name" required maxLength={64} autoComplete="off" autoFocus />
        </Field>
        <TokenScopes value={scope} onChange={setScope} />
        <Field>
          <FieldLabel htmlFor="token-expiry">{t('expires')}</FieldLabel>
          <Select value={expiry} onValueChange={setExpiry}>
            <SelectTrigger id="token-expiry" className="w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {EXPIRY.map((o) => (
                <SelectItem key={o} value={o}>
                  {t(`expiry.${o}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      </FieldGroup>
    </FormDialog>
  );
}
