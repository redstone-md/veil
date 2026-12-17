import { useTranslation } from 'react-i18next';
import type { FleetBilling } from '@/shared/api/types';

import { formatMoney } from './money';

/** The fleet's monthly cost in each currency, and what a TB served this month cost. */
export function FleetCosts({ costs }: { costs: FleetBilling['costs'] }) {
  const { t } = useTranslation('nodes');
  if (costs.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('costs.none')}</p>;
  }
  return (
    <ul className="grid gap-2">
      {costs.map((c) => (
        <li key={c.currency} className="grid gap-0.5">
          <span className="text-lg font-semibold tabular-nums">
            {formatMoney(c.monthly_cost, c.currency)}
            <span className="ml-1 text-xs font-normal text-muted-foreground">
              {t('costs.perMonth', { count: c.nodes })}
            </span>
          </span>
          <span className="text-xs text-muted-foreground tabular-nums">
            {c.cost_per_tb === null
              ? t('costs.noTraffic')
              : t('costs.perTb', { cost: formatMoney(c.cost_per_tb, c.currency) })}
          </span>
        </li>
      ))}
    </ul>
  );
}
