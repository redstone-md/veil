import { Area, AreaChart, CartesianGrid, XAxis, YAxis } from 'recharts';

import type { RatePoint } from '@/shared/api/types';
import { formatClock } from '@/shared/lib/format';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/shared/ui/card';
import {
  type ChartConfig,
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
} from '@/shared/ui/chart';

/** Hours, minutes and seconds in UTC; the window is two minutes long. */
const timeOfDay = (t: number) => new Date(t * 1000).toISOString().slice(11, 19);

const config = { mbps: { label: 'Throughput', color: 'var(--chart-1)' } } satisfies ChartConfig;

/** The fleet's combined throughput over the panel's sampling window (two minutes, a point every 5 s). */
export function ThroughputChart({ series, scope }: { series: RatePoint[]; scope: string }) {
  const data = series.map((p) => ({ t: p.t, mbps: p.bps / 1e6 }));
  return (
    <Card className="gap-4">
      <CardHeader>
        <CardTitle>Throughput</CardTitle>
        <CardDescription>{scope}, last two minutes, MB/s</CardDescription>
      </CardHeader>
      <CardContent>
        {data.length < 2 ? (
          <p className="grid h-56 place-items-center text-sm text-muted-foreground">
            Collecting samples. The chart fills in over the next minute.
          </p>
        ) : (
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
                tickFormatter={timeOfDay}
              />
              <YAxis
                width={40}
                tickLine={false}
                axisLine={false}
                tickFormatter={(v: number) => v.toFixed(1)}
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
        )}
      </CardContent>
    </Card>
  );
}
