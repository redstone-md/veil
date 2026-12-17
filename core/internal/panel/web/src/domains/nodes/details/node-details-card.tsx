import { useTranslation } from 'react-i18next';
import type { JoinedNode } from '@/shared/api/types';
import { UsageBar } from '@/shared/components/usage-bar';
import { formatDate, formatNumber } from '@/shared/lib/format';
import { Badge } from '@/shared/ui/badge';
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';

import { countryName, flag } from './countries';
import { formatMoney } from './money';

/** One fact row of the card. */
function Fact({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex justify-between gap-4">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd className="min-w-0 truncate text-right">{children}</dd>
    </div>
  );
}

/** A node's location, its traffic cap this period, and what it costs when the admin may see it. */
export function NodeDetailsCard({ node }: { node: JoinedNode }) {
  const { t } = useTranslation('nodes', { keyPrefix: 'details' });
  const traffic = node.traffic;
  const b = node.billing;
  return (
    <Card className="min-w-0 gap-3">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          {t('title')}
          {traffic.cap_reached && (
            <Badge variant="outline" className="text-destructive">
              {t('capReached')}
            </Badge>
          )}
        </CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <div className="grid gap-1.5">
          <span className="text-xs text-muted-foreground">
            {t('since', { date: formatDate(traffic.period_start) })}
          </span>
          <UsageBar used={traffic.used} limit={traffic.cap_bytes} />
        </div>
        <dl className="flex flex-col gap-2 text-sm">
          <Fact label={t('location')}>
            {node.country ? `${flag(node.country)} ${countryName(node.country)}` : t('notSet')}
            {node.region && ` · ${node.region}`}
          </Fact>
          <Fact label={t('multiplier')}>×{formatNumber(traffic.multiplier)}</Fact>
          {traffic.alert_pct !== null && (
            <Fact label={t('alertAt')}>{formatNumber(traffic.alert_pct)}%</Fact>
          )}
          {b && (
            <>
              <Fact label={t('provider')}>{b.provider || '—'}</Fact>
              <Fact label={t('monthlyCost')}>
                {b.monthly_cost === null ? '—' : formatMoney(b.monthly_cost, b.currency)}
              </Fact>
              <Fact label={t('renews')}>{b.next_renewal ?? '—'}</Fact>
            </>
          )}
        </dl>
        {b?.notes && <p className="text-sm whitespace-pre-wrap text-muted-foreground">{b.notes}</p>}
      </CardContent>
    </Card>
  );
}
