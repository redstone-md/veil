import type { JoinedNode } from '@/shared/api/types';
import { UsageBar } from '@/shared/components/usage-bar';
import { formatDate } from '@/shared/lib/format';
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
  const t = node.traffic;
  const b = node.billing;
  return (
    <Card className="min-w-0 gap-3">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          Details
          {t.cap_reached && (
            <Badge variant="outline" className="text-destructive">
              Cap reached
            </Badge>
          )}
        </CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <div className="grid gap-1.5">
          <span className="text-xs text-muted-foreground">
            Traffic since {formatDate(t.period_start)}
          </span>
          <UsageBar used={t.used} limit={t.cap_bytes} />
        </div>
        <dl className="flex flex-col gap-2 text-sm">
          <Fact label="Location">
            {node.country ? `${flag(node.country)} ${countryName(node.country)}` : 'Not set'}
            {node.region && ` · ${node.region}`}
          </Fact>
          <Fact label="Multiplier">×{t.multiplier}</Fact>
          {t.alert_pct !== null && <Fact label="Alert at">{t.alert_pct}%</Fact>}
          {b && (
            <>
              <Fact label="Provider">{b.provider || '—'}</Fact>
              <Fact label="Monthly cost">
                {b.monthly_cost === null ? '—' : formatMoney(b.monthly_cost, b.currency)}
              </Fact>
              <Fact label="Renews">{b.next_renewal ?? '—'}</Fact>
            </>
          )}
        </dl>
        {b?.notes && <p className="text-sm whitespace-pre-wrap text-muted-foreground">{b.notes}</p>}
      </CardContent>
    </Card>
  );
}
