import { Check, Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useRef, useState } from 'react';
import { toast } from 'sonner';

import { Button } from '@/shared/ui/button';

const SHOWN_MS = 1500;

/**
 * Copies text to the clipboard and says so for a moment, only while the
 * text is still the one copied: another node's link is not on the clipboard.
 */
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
  const [copiedText, setCopiedText] = useState<string | null>(null);
  const hide = useRef<ReturnType<typeof setTimeout>>(undefined);
  const done = copiedText === text;
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      className={className}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text);
        } catch {
          // No clipboard (an insecure origin) or permission refused.
          toast.error(t('copyFailed'));
          return;
        }
        setCopiedText(text);
        // A second copy restarts the moment rather than ending it early.
        clearTimeout(hide.current);
        hide.current = setTimeout(() => setCopiedText(null), SHOWN_MS);
      }}
    >
      {done ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
      {done ? t('copied') : (label ?? t('copy'))}
    </Button>
  );
}
