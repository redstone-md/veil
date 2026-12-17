import { i18n } from '@/shared/i18n';
import { Area, AreaChart, CartesianGrid, XAxis, YAxis } from 'recharts';

import type { RatePoint } from '@/shared/api/types';
import { formatClock, formatNumber } from '@/shared/lib/format';
import {
  type ChartConfig,
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
} from '@/shared/ui/chart';

/** Hours, minutes and seconds in UTC. */
const timeOfDay = (t: number) => new Date(t * 1000).toISOString().slice(11, 19);
/** Hours and minutes in UTC, for windows longer than a few minutes. */
const hourMinute = (t: number) => new Date(t * 1000).toISOString().slice(11, 16);

/** Throughput samples as an area in MB/s; `long` labels the axis in minutes instead of seconds. */
export function ThroughputChart({ series, long = false }: { series: RatePoint[]; long?: boolean }) {
  const data = series.map((p) => ({ t: p.t, mbps: p.bps / 1e6 }));
  const config = {
    mbps: { label: i18n.t('overview:traffic.title'), color: 'var(--chart-1)' },
  } satisfies ChartConfig;
  return (
    <ChartContainer config={config} className="aspect-auto h-56 w-full">
      <AreaChart data={data} margin={{ left: 0, right: 8 }}>
        <defs>
          <linearGradient id="fill-mbps" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--color-mbps)" stopOpacity={0.35} />
            <stop offset="100%" stopColor="var(--color-mbps)" stopOpacity={0.02} />
          </linearGradient>
        </defs>
        <CartesianGrid vertical={false} />
        <XAxis
          dataKey="t"
          tickLine={false}
          axisLine={false}
          tickMargin={8}
          minTickGap={48}
          tickFormatter={long ? hourMinute : timeOfDay}
        />
        <YAxis
          width={40}
          tickLine={false}
          axisLine={false}
          tickFormatter={(v: number) => formatNumber(v, 1)}
        />
        <ChartTooltip
          cursor={false}
          content={
            <ChartTooltipContent
              labelFormatter={(_, p) => formatClock(Number(p[0]?.payload?.t ?? 0))}
            />
          }
        />
        <Area
          dataKey="mbps"
          type="monotone"
          stroke="var(--color-mbps)"
          strokeWidth={1.5}
          fill="url(#fill-mbps)"
          isAnimationActive={false}
        />
      </AreaChart>
    </ChartContainer>
  );
}
