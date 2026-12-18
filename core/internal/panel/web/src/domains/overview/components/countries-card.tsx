import { useTranslation } from 'react-i18next';
import { countryName, flag } from '@/domains/nodes/details/countries';
import type { JoinedNode } from '@/shared/api/types';
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';

/** Online and total nodes per country, most nodes first; nodes without a country last. */
export function CountriesCard({ nodes }: { nodes: JoinedNode[] }) {
  const { t } = useTranslation('overview');
  const by = new Map<string, { online: number; total: number }>();
  for (const n of nodes) {
    const row = by.get(n.country) ?? { online: 0, total: 0 };
    row.total++;
    if (n.state === 'online') row.online++;
    by.set(n.country, row);
  }
  const rows = [...by].sort(
    ([a, x], [b, y]) => Number(a === '') - Number(b === '') || y.total - x.total,
  );
  return (
    <Card className="gap-3">
      <CardHeader>
        <CardTitle>{t('countries.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        <ul className="grid gap-1.5 text-sm">
          {rows.map(([code, r]) => (
            <li key={code || 'none'} className="flex items-center justify-between gap-3">
              <span className="truncate">
                {code ? `${flag(code)} ${countryName(code)}` : t('countries.none')}
              </span>
              <span className="text-xs text-muted-foreground tabular-nums">
                {t('countries.online', { online: r.online, total: r.total })}
              </span>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  );
}
