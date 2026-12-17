import { LifeBuoy } from 'lucide-react';

import { CopyButton } from '@/shared/components/copy-button';
import { Alert, AlertDescription, AlertTitle } from '@/shared/ui/alert';

/** Recovery codes, shown once: each signs in once when the authenticator app is out of reach. */
export function RecoveryCodes({ codes }: { codes: string[] }) {
  return (
    <Alert>
      <LifeBuoy />
      <AlertTitle>Recovery codes</AlertTitle>
      <AlertDescription className="grid gap-2">
        <span>
          Keep these somewhere safe, apart from your phone. Each one works once in place of a code.
          They will not be shown again.
        </span>
        <ul className="grid grid-cols-2 gap-x-4 gap-y-1 rounded-md border bg-muted px-3 py-2 font-mono text-xs text-foreground">
          {codes.map((c) => (
            <li key={c}>{c}</li>
          ))}
        </ul>
        <CopyButton text={codes.join('\n')} label="Copy codes" className="justify-self-start" />
      </AlertDescription>
    </Alert>
  );
}
