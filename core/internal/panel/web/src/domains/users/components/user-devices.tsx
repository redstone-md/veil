import { useTranslation } from 'react-i18next';
import { formatAgo } from '@/shared/lib/format';
import { useClock } from '@/shared/lib/clock';
import { Button } from '@/shared/ui/button';

import { useRemoveDevice, useUserDevices } from '../api';

/** The devices that used this user's key; removing one frees its slot. */
export function UserDevices({
  userId,
  nodeNames,
  canRemove,
}: {
  userId: string;
  nodeNames: Map<string, string>;
  canRemove: boolean;
}) {
  const { t } = useTranslation(['users', 'common']);
  const devices = useUserDevices(userId).data ?? [];
  const remove = useRemoveDevice(userId);
  const now = useClock((s) => Math.floor(s / 60) * 60);
  if (devices.length === 0)
    return <p className="text-xs text-muted-foreground">{t('devices.none')}</p>;
  return (
    <ul className="grid gap-2">
      {devices.map((d) => (
        <li key={d.id} className="flex items-center gap-2 text-sm">
          <span className="min-w-0 flex-1 truncate">{d.name || t('devices.unnamed')}</span>
          <span className="text-xs text-muted-foreground">
            {nodeNames.get(d.last_node) ?? d.last_node} · {formatAgo(d.last_seen, now)}
          </span>
          {canRemove && (
            <Button
              variant="outline"
              size="xs"
              disabled={remove.isPending}
              onClick={() => remove.mutate(d.id)}
            >
              {t('common:remove')}
            </Button>
          )}
        </li>
      ))}
    </ul>
  );
}
