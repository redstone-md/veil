import { KeyRound } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { CopyButton } from '@/shared/components/copy-button';
import { Alert, AlertDescription, AlertTitle } from '@/shared/ui/alert';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog';

/** A secret's text with a copy button. */
export function SecretValue({ secret }: { secret: string }) {
  return (
    <div className="flex items-center gap-2 rounded-md border bg-muted px-3 py-2">
      <code className="min-w-0 flex-1 font-mono text-xs break-all text-foreground">{secret}</code>
      <CopyButton text={secret} className="h-7" />
    </div>
  );
}

/** A secret the panel will not show again: a password, an API token or a signing secret. */
export function SecretOnce({ title, secret }: { title: string; secret: string }) {
  const { t } = useTranslation();
  return (
    <Alert>
      <KeyRound />
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription className="grid gap-2">
        <span>{t('secretOnce')}</span>
        <SecretValue secret={secret} />
      </AlertDescription>
    </Alert>
  );
}

type DialogProps = {
  title: string;
  /** The secret's name above it, such as "One-time password". */
  label: string;
  /** Opens the dialog while set. */
  secret: string | null;
  onClose: () => void;
};

/** A secret issued from a row menu, shown once in a dialog of its own until Done. */
export function SecretOnceDialog({ title, label, secret, onClose }: DialogProps) {
  const { t } = useTranslation();
  return (
    <Dialog open={secret !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        {secret && <SecretOnce title={label} secret={secret} />}
        <DialogFooter>
          <Button onClick={onClose}>{t('done')}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
