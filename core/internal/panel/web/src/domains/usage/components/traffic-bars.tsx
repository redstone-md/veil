import { i18n } from '@/shared/i18n';
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from 'recharts';

import type { UsageBucket } from '../types';
import { formatBytes, formatClock, formatDate, formatDayMonth } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import {
  type ChartConfig,
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
} from '@/shared/ui/chart';

const HOUR = 3600;

/** Short axis labels: the hour of day for hourly buckets within a day, else the date. */
function tickLabel(t: number, step: number, span: number): string {
  if (step <= HOUR && span <= 86400) return formatClock(t).replace(' UTC', '');
  return formatDayMonth(t);
}

/** A bucket's full label in the tooltip: date and hour for hourly buckets, else the date. */
function bucketLabel(t: number, step: number): string {
  return step <= HOUR ? `${formatDate(t)}, ${formatClock(t)}` : formatDate(t);
}

type Props = { series: UsageBucket[]; step: number; className?: string };

/** Traffic per bucket as bars, from the usage history API. */
export function TrafficBars({ series, step, className }: Props) {
  const span = series.length * step;
  const config = {
    bytes: { label: i18n.t('usage:traffic'), color: 'var(--chart-2)' },
  } satisfies ChartConfig;
  return (
    <ChartContainer config={config} className={cn('aspect-auto h-56 w-full', className)}>
      <BarChart data={series} margin={{ left: 0, right: 8 }}>
        <CartesianGrid vertical={false} />
        <XAxis
          dataKey="t"
          tickLine={false}
          axisLine={false}
          tickMargin={8}
          minTickGap={32}
          tickFormatter={(t: number) => tickLabel(t, step, span)}
        />
        <YAxis
          width={56}
          tickLine={false}
          axisLine={false}
          tickFormatter={(v: number) => formatBytes(v)}
        />
        <ChartTooltip
          cursor={false}
          content={
            <ChartTooltipContent
              labelFormatter={(_, p) => bucketLabel(Number(p[0]?.payload?.t ?? 0), step)}
              formatter={(v) => formatBytes(Number(v))}
            />
          }
        />
        <Bar dataKey="bytes" fill="var(--color-bytes)" radius={2} isAnimationActive={false} />
      </BarChart>
    </ChartContainer>
  );
}
