import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';

import { useClock } from '@/shared/lib/clock';
import { formatAgo } from '@/shared/lib/format';
import { Button } from '@/shared/ui/button';

import { useRecentActivity } from '../api';
import { actionLabel, actorLabel } from '../labels';

/** The latest audit entries about one target, with a way to the full list. */
export function RecentActivity({ target }: { target: string }) {
  const entries = useRecentActivity(target, true).data?.items ?? [];
  const now = useClock((s) => Math.floor(s / 60) * 60);
  const { t } = useTranslation('audit');
  return (
    <div className="grid gap-2">
      {entries.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('recent.empty')}</p>
      ) : (
        <ul className="grid gap-2">
          {entries.map((e) => (
            <li key={e.id} className="flex items-center gap-2 text-sm">
              <span className="min-w-0 flex-1 truncate">{actionLabel(e.action)}</span>
              <span className="text-xs text-muted-foreground">
                {actorLabel(e)} · {formatAgo(e.at, now)}
              </span>
            </li>
          ))}
        </ul>
      )}
      <Button variant="outline" size="sm" className="w-fit" asChild>
        <Link to={`/audit?target=${encodeURIComponent(target)}`}>{t('recent.open')}</Link>
      </Button>
    </div>
  );
}
