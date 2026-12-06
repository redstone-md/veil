import type { RatePoint } from '../api/types';
import './sparkline.css';

/** One bar per 10 s, the cadence nodes report usage at; 12 bars make two minutes. */
const STEP_S = 10;
const BARS = 12;
const PITCH = 12;
const BAR_W = 8;
const HEIGHT = 36;
const WIDTH = (BARS - 1) * PITCH + BAR_W;
const BASELINE = 2;

type Bar = { slot: number; bps: number };

/**
 * The panel samples faster than one bar per step, so samples are averaged
 * per 10 s slot. One slot more than fits is kept, so the bar leaving on the
 * left can fade out.
 */
function toBars(series: readonly RatePoint[]): Bar[] {
  const slots = new Map<number, { sum: number; n: number }>();
  for (const { t, bps } of series) {
    const slot = Math.floor(t / STEP_S);
    const acc = slots.get(slot) ?? { sum: 0, n: 0 };
    slots.set(slot, { sum: acc.sum + bps, n: acc.n + 1 });
  }
  return [...slots]
    .sort(([a], [b]) => a - b)
    .slice(-(BARS + 1))
    .map(([slot, { sum, n }]) => ({ slot, bps: sum / n }));
}

/**
 * Fleet throughput over the last two minutes. Bars are keyed by their time
 * slot, so on each new slot every bar slides one pitch left, the new bar grows
 * from the baseline and the oldest fades out. All zero draws one baseline.
 */
export function Sparkline({ series }: { series: readonly RatePoint[] }) {
  const bars = toBars(series);
  const max = Math.max(0, ...bars.map((b) => b.bps));
  const label =
    max > 0 ? 'Throughput over the last two minutes' : 'No traffic in the last two minutes';

  return (
    <svg class="spark" viewBox={`0 0 ${WIDTH} ${HEIGHT}`} role="img" aria-label={label}>
      {max === 0 ? (
        <rect y={HEIGHT - BASELINE} width={WIDTH} height={BASELINE} rx={1} />
      ) : (
        bars.map((bar, i) => {
          const pos = BARS - bars.length + i;
          const h = Math.max(BASELINE, Math.round((bar.bps / max) * HEIGHT));
          const newest = i === bars.length - 1;
          return (
            <g
              key={bar.slot}
              class={pos < 0 ? 'spark-bar is-leaving' : 'spark-bar'}
              style={{ transform: `translateX(${pos * PITCH}px)` }}
            >
              <rect
                class={newest ? 'now' : undefined}
                y={HEIGHT - h}
                width={BAR_W}
                height={h}
                rx={1.5}
              />
            </g>
          );
        })
      )}
    </svg>
  );
}
