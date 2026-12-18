import { useTranslation } from 'react-i18next';
import { countryName, flag } from '@/domains/nodes/details/countries';
import type { JoinedNode } from '@/shared/api/types';
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';

type Tally = { online: number; total: number };

/** Adds a node to a tally. */
function count(tally: Tally | undefined, node: JoinedNode): Tally {
  const t = tally ?? { online: 0, total: 0 };
  return { online: t.online + Number(node.state === 'online'), total: t.total + 1 };
}

/** Most nodes first; the unset place ("") last. */
const busiest = <T extends Tally>([a, x]: [string, T], [b, y]: [string, T]) =>
  Number(a === '') - Number(b === '') || y.total - x.total;

/**
 * Online and total nodes per country, most nodes first, each with its
 * regions under it; nodes without a country last.
 */
export function CountriesCard({ nodes }: { nodes: JoinedNode[] }) {
  const { t } = useTranslation('overview');
  const by = new Map<string, Tally & { regions: Map<string, Tally> }>();
  for (const n of nodes) {
    const row = by.get(n.country);
    const regions = row?.regions ?? new Map<string, Tally>();
    if (n.region) regions.set(n.region, count(regions.get(n.region), n));
    by.set(n.country, { ...count(row, n), regions });
  }
  const figure = (r: Tally) => (
    <span className="text-xs text-muted-foreground tabular-nums">
      {t('countries.online', { online: r.online, total: r.total })}
    </span>
  );
  return (
    <Card className="gap-3">
      <CardHeader>
        <CardTitle>{t('countries.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        <ul className="grid gap-1.5 text-sm">
          {[...by].sort(busiest).map(([code, r]) => [
            <li key={code || 'none'} className="flex items-center justify-between gap-3">
              <span className="truncate">
                {code ? `${flag(code)} ${countryName(code)}` : t('countries.none')}
              </span>
              {figure(r)}
            </li>,
            ...[...r.regions].sort(busiest).map(([region, rr]) => (
              <li
                key={`${code}/${region}`}
                className="flex items-center justify-between gap-3 pl-6 text-muted-foreground"
              >
                <span className="truncate">{region}</span>
                {figure(rr)}
              </li>
            )),
          ])}
        </ul>
      </CardContent>
    </Card>
  );
}
