import { useTranslation } from 'react-i18next';

import { ApiError } from '@/shared/api/client';
import { useCan } from '@/shared/api/me';
import { CopyButton } from '@/shared/components/copy-button';
import { shortenLink } from '@/shared/lib/format';
import { Skeleton } from '@/shared/ui/skeleton';

import { useUserLink } from '../api';
import { ResetKeyButton } from './reset-key-button';

/**
 * The user's QR code and link; fetched while shown, then forgotten, since it
 * carries their key. A user without a stored key gets the reset that makes one.
 */
export function UserLink({ id }: { id: string }) {
  const { t } = useTranslation('users');
  const link = useUserLink(id);
  const can = useCan();
  if (link.isPending) return <Skeleton className="h-28" />;
  if (link.error) {
    const code = link.error instanceof ApiError ? link.error.code : undefined;
    return (
      <div className="grid gap-2 rounded-md border border-dashed p-3">
        <p className="text-xs text-muted-foreground">
          {code === 'no_nodes' ? t('link.noNodes') : link.error.message}
        </p>
        {code === 'no_private_key' && can('users:write') && <ResetKeyButton id={id} size="sm" />}
      </div>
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
