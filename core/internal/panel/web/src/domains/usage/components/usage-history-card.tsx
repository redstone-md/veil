import { useState } from 'react';

import type { UsageRange, UsageScope } from '../types';
import { formatBytes } from '@/shared/lib/format';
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

const RANGE_LABEL: Record<UsageRange, string> = {
  '24h': '24 h',
  '7d': '7 days',
  '30d': '30 days',
  '90d': '90 days',
  '365d': '1 year',
};

const RANGE_SPAN: Record<UsageRange, string> = {
  '24h': 'Last 24 hours, per hour',
  '7d': 'Last 7 days, per hour',
  '30d': 'Last 30 days, per day',
  '90d': 'Last 90 days, per day',
  '365d': 'Last year, per day',
};

type Props = {
  scope: Exclude<UsageScope, 'fleet'>;
  id: string;
  ranges?: UsageRange[];
};

/** A node's or user's traffic over a chosen range, as bars with the range's total. */
export function UsageHistoryCard({ scope, id, ranges = ['24h', '7d', '30d', '90d'] }: Props) {
  const [range, setRange] = useState<UsageRange>(ranges[0] ?? '24h');
  const usage = useUsage(scope, range, id).data;
  return (
    <Card className="gap-4">
      <CardHeader>
        <CardTitle>Traffic history</CardTitle>
        <CardDescription>
          {RANGE_SPAN[range]}
          {usage && ` · ${formatBytes(usage.total_bytes)}`}
        </CardDescription>
        <CardAction>
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            aria-label="History range"
            value={range}
            onValueChange={(v) => v && setRange(v as UsageRange)}
          >
            {ranges.map((r) => (
              <ToggleGroupItem key={r} value={r}>
                {RANGE_LABEL[r]}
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
            Loading history.
          </p>
        )}
      </CardContent>
    </Card>
  );
}

/** A user's traffic per day over the last 30 days, compact, for their sheet. */
export function UserUsageHistory({ userId }: { userId: string }) {
  const usage = useUsage('user', '30d', userId).data;
  if (!usage) return <p className="text-xs text-muted-foreground">Loading history.</p>;
  return (
    <div className="grid gap-1">
      <p className="text-xs text-muted-foreground">
        {formatBytes(usage.total_bytes)} over the last 30 days, per day (UTC)
      </p>
      <TrafficBars series={usage.series} step={usage.step} className="h-32" />
    </div>
  );
}
