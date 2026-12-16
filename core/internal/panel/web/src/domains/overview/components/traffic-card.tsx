import { useState } from 'react';

import { useUsage } from '@/domains/usage/api';
import { TrafficBars } from '@/domains/usage/components/traffic-bars';
import type { UsageRange } from '@/domains/usage/types';
import type { RatePoint } from '@/shared/api/types';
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

import { ThroughputChart } from './throughput-chart';

type View = 'live' | Extract<UsageRange, '24h' | '7d' | '30d'>;

const VIEWS: { value: View; label: string }[] = [
  { value: 'live', label: '2 min' },
  { value: '24h', label: '24 h' },
  { value: '7d', label: '7 days' },
  { value: '30d', label: '30 days' },
];

const SPAN: Record<Exclude<View, 'live'>, string> = {
  '24h': 'last 24 hours',
  '7d': 'last 7 days, per hour',
  '30d': 'last 30 days, per day',
};

function Waiting({ children }: { children: string }) {
  return <p className="grid h-56 place-items-center text-sm text-muted-foreground">{children}</p>;
}

/**
 * The fleet's throughput: live over the panel's two-minute sampling window,
 * then per-minute throughput over a day and traffic per hour or day from the
 * usage history.
 */
export function TrafficCard({ live, scope }: { live: RatePoint[]; scope: string }) {
  const [view, setView] = useState<View>('live');
  const history = useUsage('fleet', view === 'live' ? '24h' : view, '', view !== 'live').data;
  const rate = history?.rate ?? [];

  let description = `${scope}, last two minutes, MB/s`;
  let body =
    live.length < 2 ? (
      <Waiting>Collecting samples. The chart fills in over the next minute.</Waiting>
    ) : (
      <ThroughputChart series={live} />
    );
  if (view !== 'live') {
    description = history
      ? `${scope}, ${SPAN[view]} · ${formatBytes(history.total_bytes)} carried`
      : `${scope}, ${SPAN[view]}`;
    if (!history) body = <Waiting>Loading history.</Waiting>;
    else if (view === '24h' && rate.length >= 2) body = <ThroughputChart series={rate} long />;
    else body = <TrafficBars series={history.series} step={history.step} />;
    if (view === '24h' && rate.length >= 2) description += ', MB/s';
  }

  return (
    <Card className="gap-4">
      <CardHeader>
        <CardTitle>Throughput</CardTitle>
        <CardDescription>{description}</CardDescription>
        <CardAction>
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            aria-label="Chart range"
            value={view}
            onValueChange={(v) => v && setView(v as View)}
          >
            {VIEWS.map((v) => (
              <ToggleGroupItem key={v.value} value={v.value}>
                {v.label}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </CardAction>
      </CardHeader>
      <CardContent>{body}</CardContent>
    </Card>
  );
}
