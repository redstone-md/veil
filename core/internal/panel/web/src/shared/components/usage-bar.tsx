import { formatBytes } from '@/shared/lib/format';
import { i18n } from '@/shared/i18n';
import { cn } from '@/shared/lib/utils';

/**
 * Use against a limit: the figure, the share and a thin bar that turns amber
 * at 90 % and red at the limit. Figures are bytes unless format says otherwise.
 */
export function UsageBar({
  used,
  limit,
  format = formatBytes,
}: {
  used: number;
  limit?: number | null;
  format?: (n: number) => string;
}) {
  if (!limit) {
    return (
      <div className="grid gap-1 text-xs">
        <div className="flex justify-between gap-2">
          <span className="tabular-nums">{format(used)}</span>
          <span className="text-muted-foreground">{i18n.t('common:noLimit')}</span>
        </div>
        <div className="h-1 rounded-[1px] bg-border" />
      </div>
    );
  }
  const pct = Math.min(100, Math.round((used / limit) * 100));
  const tone = pct >= 100 ? 'bg-destructive' : pct >= 90 ? 'bg-chart-3' : 'bg-muted-foreground';
  const text =
    pct >= 100 ? 'text-destructive' : pct >= 90 ? 'text-chart-3' : 'text-muted-foreground';
  return (
    <div className="grid gap-1 text-xs">
      <div className="flex justify-between gap-2">
        <span className="tabular-nums">
          {format(used)}{' '}
          <span className="text-muted-foreground">
            {i18n.t('common:ofTotal', { total: format(limit) })}
          </span>
        </span>
        <span className={cn('tabular-nums', text)}>{pct}%</span>
      </div>
      <div className="h-1 rounded-[1px] bg-border">
        <div className={cn('h-1 rounded-[1px]', tone)} style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}
