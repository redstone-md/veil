import { KeyRound } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { CopyButton } from '@/shared/components/copy-button';
import { Alert, AlertDescription, AlertTitle } from '@/shared/ui/alert';

/** A secret the panel will not show again: a password or an API token, with a copy button. */
export function SecretOnce({ title, secret }: { title: string; secret: string }) {
  const { t } = useTranslation('access');
  return (
    <Alert>
      <KeyRound />
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription className="grid gap-2">
        <span>{t('secretOnce')}</span>
        <div className="flex items-center gap-2 rounded-md border bg-muted px-3 py-2">
          <code className="min-w-0 flex-1 font-mono text-xs break-all text-foreground">
            {secret}
          </code>
          <CopyButton text={secret} className="h-7" />
        </div>
      </AlertDescription>
    </Alert>
  );
}
