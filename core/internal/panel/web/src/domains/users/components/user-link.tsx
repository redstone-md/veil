import { useTranslation } from 'react-i18next';
import { ApiError } from '@/shared/api/client';
import { CopyButton } from '@/shared/components/copy-button';
import { shortenLink } from '@/shared/lib/format';
import { Skeleton } from '@/shared/ui/skeleton';

import { useUserLink } from '../api';

/** The user's QR code and link; fetched while shown, then forgotten, since it carries their key. */
export function UserLink({ id }: { id: string }) {
  const { t } = useTranslation('users');
  const link = useUserLink(id);
  if (link.isPending) return <Skeleton className="h-28" />;
  if (link.error) {
    const noNodes = link.error instanceof ApiError && link.error.status === 409;
    return (
      <p className="rounded-md border border-dashed p-3 text-xs text-muted-foreground">
        {noNodes ? t('link.noNodes') : link.error.message}
      </p>
    );
  }
  return (
    <div className="flex gap-4">
      {link.data.qr_png && (
        <img
          src={`data:image/png;base64,${link.data.qr_png}`}
          alt={t('link.qr')}
          className="size-28 rounded-sm bg-white p-1.5 [image-rendering:pixelated]"
        />
      )}
      <div className="grid min-w-0 content-start gap-2">
        <code className="truncate font-mono text-xs text-muted-foreground">
          {shortenLink(link.data.link)}
        </code>
        <CopyButton text={link.data.link} label={t('link.copy')} className="w-fit" />
        <p className="text-xs text-muted-foreground">{t('link.hint')}</p>
      </div>
    </div>
  );
}
