import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';

import { FleetCosts } from '@/domains/nodes/details/fleet-costs';
import { formatMoney } from '@/domains/nodes/details/money';
import type { FleetBilling } from '@/shared/api/types';

import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';

/** What the fleet costs a month and which nodes renew within a week. */
export function BillingCard({ billing }: { billing: FleetBilling }) {
  const { t } = useTranslation(['overview', 'common']);
  return (
    <Card className="gap-3">
      <CardHeader>
        <CardTitle>{t('billing.title')}</CardTitle>
      </CardHeader>
      <CardContent className="grid gap-4">
        <FleetCosts costs={billing.costs} />
        <div className="grid gap-2">
          <span className="text-xs text-muted-foreground">{t('billing.renewals')}</span>
          {billing.renewals.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('billing.none')}</p>
          ) : (
            <ul className="grid gap-1.5 text-sm">
              {billing.renewals.map((r) => (
                <li key={r.node_id} className="flex items-center justify-between gap-3">
                  <Link
                    to={`/nodes?node=${encodeURIComponent(r.node_id)}`}
                    className="truncate font-mono hover:underline"
                  >
                    {r.name}
                  </Link>
                  <span className="text-xs text-muted-foreground tabular-nums">
                    {r.days_left === 0
                      ? t('common:expiry.today')
                      : t('common:expiry.inDays', { count: r.days_left })}
                    {r.monthly_cost !== null && ` · ${formatMoney(r.monthly_cost, r.currency)}`}
                    {r.provider && ` · ${r.provider}`}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
