import type { ReactNode } from 'react';

import { decimalMark } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';

import CountUp from './count-up';

type Props = {
  label: string;
  value: number;
  /** Digits after the point. */
  decimals?: number;
  unit?: string;
  foot: ReactNode;
  /** Colours the dot before the label, for figures that are live. */
  live?: boolean;
};

/**
 * One headline figure. The digits roll to each new value as polls land, so a
 * change reads as movement instead of a flicker.
 */
export function KpiCard({ label, value, decimals = 0, unit, foot, live }: Props) {
  return (
    <Card className="gap-3 py-4">
      <CardHeader className="px-4">
        <CardTitle className="flex items-center gap-2 text-xs font-normal text-muted-foreground">
          {live && <span className="size-1.5 rounded-full bg-primary" aria-hidden />}
          {label}
        </CardTitle>
      </CardHeader>
      <CardContent className="grid gap-1 px-4">
        <div className="flex items-baseline gap-1.5">
          <CountUp
            to={value}
            decimals={decimals}
            separator=" "
            decimal={decimalMark()}
            mode="roll"
            trigger="load"
            duration={0.8}
            className="text-[28px] leading-none font-semibold tabular-nums"
          />
          {unit && <span className="text-sm text-muted-foreground">{unit}</span>}
        </div>
        <p className={cn('text-xs text-muted-foreground')}>{foot}</p>
      </CardContent>
    </Card>
  );
}
