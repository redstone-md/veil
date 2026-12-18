import { useTranslation } from 'react-i18next';
import { useState } from 'react';

import { useUsage } from '@/domains/usage/api';
import { TrafficBars } from '@/domains/usage/components/traffic-bars';
import type { UsageRange } from '@/domains/usage/types';
import type { RatePoint } from '@/shared/api/types';
import { formatBytes } from '@/shared/lib/format';
import { oneOf } from '@/shared/lib/one-of';
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/shared/ui/card';
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group';

import { ThroughputChart } from './throughput-chart';

type View = 'live' | Extract<UsageRange, '24h' | '7d' | '30d'>;

const VIEWS: readonly View[] = ['live', '24h', '7d', '30d'];

function Waiting({ children }: { children: string }) {
  return <p className="grid h-56 place-items-center text-sm text-muted-foreground">{children}</p>;
}

/**
 * The fleet's throughput: live over the panel's two-minute sampling window,
 * then per-minute throughput over a day and traffic per hour or day from the
 * usage history. Without `live` (the overview is narrowed to workspaces,
 * and the panel samples only the whole fleet) only the history is offered.
 */
export function TrafficCard({ live, scope }: { live?: RatePoint[]; scope: string }) {
  const views = live ? VIEWS : VIEWS.filter((v) => v !== 'live');
  const [picked, setView] = useState<View>('live');
  const view: View = live || picked !== 'live' ? picked : '24h';
  const history = useUsage('fleet', view === 'live' ? '24h' : view, '', view !== 'live').data;
  const rate = history?.rate ?? [];
  const { t } = useTranslation('overview');

  let description = t('traffic.live', { scope });
  let body =
    !live || live.length < 2 ? (
      <Waiting>{t('traffic.collecting')}</Waiting>
    ) : (
      <ThroughputChart series={live} />
    );
  if (view !== 'live') {
    const span = t(`traffic.span.${view}`, { scope });
    description = history
      ? t('traffic.carried', { span, total: formatBytes(history.total_bytes) })
      : span;
    if (!history) body = <Waiting>{t('traffic.loading')}</Waiting>;
    else if (view === '24h' && rate.length >= 2) body = <ThroughputChart series={rate} long />;
    else body = <TrafficBars series={history.series} step={history.step} />;
    if (view === '24h' && rate.length >= 2) description = t('traffic.withRate', { description });
  }

  return (
    <Card className="gap-4">
      <CardHeader>
        <CardTitle>{t('traffic.title')}</CardTitle>
        <CardDescription>{description}</CardDescription>
        <CardAction>
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            aria-label={t('traffic.range')}
            value={view}
            onValueChange={(v) => setView((current) => oneOf(views, v) ?? current)}
          >
            {views.map((v) => (
              <ToggleGroupItem key={v} value={v}>
                {t(`traffic.view.${v}`)}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </CardAction>
      </CardHeader>
      <CardContent>{body}</CardContent>
    </Card>
  );
}
