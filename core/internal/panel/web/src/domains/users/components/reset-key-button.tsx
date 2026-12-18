import { useTranslation } from 'react-i18next';
import type { ComponentProps } from 'react';
import { toast } from 'sonner';

import { Confirm } from '@/shared/components/confirm';
import { Button } from '@/shared/ui/button';

import { useResetKey } from '../api';

/** Gives the user a new key pair, after asking: their old link stops working. */
export function ResetKeyButton({
  id,
  size,
}: {
  id: string;
  size?: ComponentProps<typeof Button>['size'];
}) {
  const { t } = useTranslation('users');
  const reset = useResetKey();
  return (
    <Confirm
      trigger={
        <Button variant="outline" size={size} className="w-fit" disabled={reset.isPending}>
          {t('sheet.resetKey')}
        </Button>
      }
      title={t('sheet.resetKeyTitle')}
      description={t('sheet.resetKeyDescription')}
      action={t('sheet.resetKey')}
      onConfirm={() => reset.mutate(id, { onSuccess: () => toast.success(t('sheet.newKey')) })}
    />
  );
}
