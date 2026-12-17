import type { FleetBilling } from '@/shared/api/types';
import { plural } from '@/shared/lib/format';

import { formatMoney } from './money';

/** The fleet's monthly cost in each currency, and what a TB served this month cost. */
export function FleetCosts({ costs }: { costs: FleetBilling['costs'] }) {
  if (costs.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        No node has a cost yet. Add one under a node's Details.
      </p>
    );
  }
  return (
    <ul className="grid gap-2">
      {costs.map((c) => (
        <li key={c.currency} className="grid gap-0.5">
          <span className="text-lg font-semibold tabular-nums">
            {formatMoney(c.monthly_cost, c.currency)}
            <span className="ml-1 text-xs font-normal text-muted-foreground">
              a month · {plural(c.nodes, 'node')}
            </span>
          </span>
          <span className="text-xs text-muted-foreground tabular-nums">
            {c.cost_per_tb === null
              ? 'No traffic this month yet'
              : `${formatMoney(c.cost_per_tb, c.currency)} per TB served this month`}
          </span>
        </li>
      ))}
    </ul>
  );
}
