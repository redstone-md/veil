import { useTranslation } from 'react-i18next';
import { useState } from 'react';

import type { UsageRange, UsageScope } from '../types';
import { formatBytes } from '@/shared/lib/format';
import { oneOf } from '@/shared/lib/one-of';
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/shared/ui/card';
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group';

import { useUsage } from '../api';
import { TrafficBars } from './traffic-bars';

type Props = {
  scope: Exclude<UsageScope, 'fleet'>;
  id: string;
  ranges?: UsageRange[];
};

/** A node's or user's traffic over a chosen range, as bars with the range's total. */
export function UsageHistoryCard({ scope, id, ranges = ['24h', '7d', '30d', '90d'] }: Props) {
  const [range, setRange] = useState<UsageRange>(ranges[0] ?? '24h');
  const usage = useUsage(scope, range, id).data;
  const { t } = useTranslation('usage');
  return (
    <Card className="gap-4">
      <CardHeader>
        <CardTitle>{t('history.title')}</CardTitle>
        <CardDescription>
          {t(`span.${range}`)}
          {usage && ` · ${formatBytes(usage.total_bytes)}`}
        </CardDescription>
        <CardAction>
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            aria-label={t('history.range')}
            value={range}
            onValueChange={(v) => setRange((r) => oneOf(ranges, v) ?? r)}
          >
            {ranges.map((r) => (
              <ToggleGroupItem key={r} value={r}>
                {t(`range.${r}`)}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </CardAction>
      </CardHeader>
      <CardContent>
        {usage ? (
          <TrafficBars series={usage.series} step={usage.step} />
        ) : (
          <p className="grid h-56 place-items-center text-sm text-muted-foreground">
            {t('history.loading')}
          </p>
        )}
      </CardContent>
    </Card>
  );
}

/** A user's traffic per day over the last 30 days, compact, for their sheet. */
export function UserUsageHistory({ userId }: { userId: string }) {
  const usage = useUsage('user', '30d', userId).data;
  const { t } = useTranslation('usage');
  if (!usage) return <p className="text-xs text-muted-foreground">{t('history.loading')}</p>;
  return (
    <div className="grid gap-1">
      <p className="text-xs text-muted-foreground">
        {t('history.user', { total: formatBytes(usage.total_bytes) })}
      </p>
      <TrafficBars series={usage.series} step={usage.step} className="h-32" />
    </div>
  );
}
