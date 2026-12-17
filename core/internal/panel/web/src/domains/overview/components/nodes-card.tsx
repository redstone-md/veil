import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';

import type { JoinedNode } from '@/shared/api/types';
import { formatBytes, formatRate } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

const SHOWN = 6;

/** The busiest nodes now, offline ones first. */
export function NodesCard({ nodes }: { nodes: JoinedNode[] }) {
  const { t } = useTranslation('overview');
  const sorted = [...nodes].sort(
    (a, b) =>
      Number(a.state === 'online') - Number(b.state === 'online') || b.rate_bps - a.rate_bps,
  );
  return (
    <Card className="gap-2">
      <CardHeader>
        <CardTitle>{t('nodes.title')}</CardTitle>
        <CardAction>
          <Link to="/nodes" className="text-xs text-muted-foreground hover:text-foreground">
            {t('nodes.all')}
          </Link>
        </CardAction>
      </CardHeader>
      <CardContent className="px-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="pl-6">{t('nodes.node')}</TableHead>
              <TableHead>{t('nodes.state')}</TableHead>
              <TableHead className="text-right">{t('nodes.sessions')}</TableHead>
              <TableHead className="text-right">{t('nodes.now')}</TableHead>
              <TableHead className="pr-6 text-right">{t('nodes.month')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {sorted.slice(0, SHOWN).map((n) => {
              const online = n.state === 'online';
              return (
                <TableRow key={n.id}>
                  <TableCell className="pl-6 font-mono">
                    <Link
                      to={`/nodes?node=${encodeURIComponent(n.id)}`}
                      className="hover:underline"
                    >
                      {n.name}
                    </Link>
                  </TableCell>
                  <TableCell
                    className={cn('text-xs', online ? 'text-emerald-400' : 'text-destructive')}
                  >
                    {online ? t('nodes.online') : t('nodes.offline')}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {online ? (n.info?.sessions ?? 0) : '—'}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {online ? formatRate(n.rate_bps) : '—'}
                  </TableCell>
                  <TableCell className="pr-6 text-right tabular-nums">
                    {formatBytes(n.used_month)}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  );
}
