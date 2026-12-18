import { Check, Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useState } from 'react';

import { Button } from '@/shared/ui/button';

const SHOWN_MS = 1500;

/** Copies text to the clipboard and says so for a moment. */
export function CopyButton({
  text,
  label,
  className,
}: {
  text: string;
  label?: string;
  className?: string;
}) {
  const { t } = useTranslation();
  const [done, setDone] = useState(false);
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      className={className}
      onClick={async () => {
        await navigator.clipboard.writeText(text);
        setDone(true);
        setTimeout(() => setDone(false), SHOWN_MS);
      }}
    >
      {done ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
      {done ? t('copied') : (label ?? t('copy'))}
    </Button>
  );
}
