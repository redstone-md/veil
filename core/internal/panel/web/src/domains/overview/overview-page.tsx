import { useTranslation } from 'react-i18next';
import { isJoined, useNodes } from '@/domains/nodes/api';
import { useFleetBilling, useSeesCosts } from '@/domains/nodes/details/api';
import { useMode } from '@/domains/nodes/mode';
import { TopUsersCard } from '@/domains/usage/components/top-users-card';
import { useUsers } from '@/domains/users/api';
import { useWorkspaceChrome } from '@/domains/workspaces/api';
import { useCan, useMe } from '@/shared/api/me';
import { useVersion } from '@/shared/api/version';
import { KpiCard } from '@/shared/components/kpi-card';
import { PageTitle } from '@/shared/components/page-title';
import { useClock } from '@/shared/lib/clock';
import { bytesFigure, formatNumber, monthName } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { useUi } from '@/shared/state/ui';
import { Skeleton } from '@/shared/ui/skeleton';

import { useOverview } from './api';
import { attentionItems } from './components/attention';
import { AttentionCard } from './components/attention-card';
import { BillingCard } from './components/billing-card';
import { CountriesCard } from './components/countries-card';
import { NodesCard } from './components/nodes-card';
import { GrowCard, ServerCard } from './components/server-card';
import { TrafficCard } from './components/traffic-card';

/** The first page after signing in: live figures, throughput, and what needs a person. */
export function OverviewPage() {
  const mode = useMode();
  const fleet = mode === 'fleet';
  const can = useCan();
  const workspaceAdmin = useMe().data?.workspace_admin ?? false;
  const filtered = useWorkspaceChrome().current !== '';
  const overview = useOverview().data;
  const nodes = (useNodes().data ?? []).filter(isJoined);
  const users = useUsers().data ?? [];
  const version = useVersion().data?.version;
  const now = useClock((s) => Math.floor(s / 60) * 60);
  const { t } = useTranslation(['overview', 'common']);
  const open = useUi((s) => s.open);
  const seesCosts = useSeesCosts();
  const billing = useFleetBilling(fleet && seesCosts).data;

  if (!overview) {
    return (
      <div className="grid gap-4 p-4 md:p-6">
        <Skeleton className="h-8 w-64" />
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-28" />
          ))}
        </div>
        <Skeleton className="h-72" />
      </div>
    );
  }

  const month = bytesFigure(overview.bytes_used_month);
  const attention = attentionItems(nodes, users, version, now);
  const located = nodes.some((n) => n.country || n.region);
  const atLimit = t('summary.atLimit', { count: overview.users_at_quota });
  const summary = fleet
    ? `${t('summary.online', { online: overview.nodes_online, count: nodes.length })} · ${atLimit}`
    : `${t('summary.active', { count: overview.users_active })} · ${atLimit}`;
  const scope = fleet ? t('scope.fleet') : t('scope.single');
  // The panel samples throughput for the whole fleet only.
  const live = workspaceAdmin || filtered ? undefined : overview.rate_series;

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle title={t('title')} summary={summary} />
      <div
        className={cn(
          'grid gap-4 sm:grid-cols-2',
          overview.rate_bps === undefined ? 'xl:grid-cols-3' : 'xl:grid-cols-4',
        )}
      >
        {overview.rate_bps !== undefined && (
          <KpiCard
            live
            label={t('kpi.throughput')}
            value={overview.rate_bps / 1e6}
            decimals={2}
            unit={t('common:units.mb') + t('common:units.perSecond')}
            foot={
              fleet
                ? t('kpi.throughputFleet', { count: overview.nodes_online })
                : t('kpi.throughputSingle')
            }
          />
        )}
        <KpiCard
          label={t('kpi.active')}
          value={overview.users_active}
          foot={
            t('kpi.ofUsers', {
              count: overview.users_total,
              total: formatNumber(overview.users_total),
            }) +
            (overview.users_on_hold
              ? ` · ${t('kpi.onHold', { count: overview.users_on_hold, total: formatNumber(overview.users_on_hold) })}`
              : '')
          }
        />
        <KpiCard
          label={t('kpi.month', { month: monthName(now) })}
          value={month.value}
          decimals={month.digits}
          unit={month.unit}
          foot={fleet ? t('kpi.monthFleet') : t('kpi.monthSingle')}
        />
        {fleet ? (
          <KpiCard
            label={t('kpi.nodesOnline')}
            value={overview.nodes_online}
            unit={t('common:ofTotal', { total: nodes.length })}
            foot={overview.nodes_online < nodes.length ? t('kpi.someSilent') : t('kpi.allAnswer')}
          />
        ) : (
          <KpiCard
            label={t('kpi.atLimit')}
            value={overview.users_at_quota}
            unit={t('common:ofTotal', { total: overview.users_with_quota })}
            foot={t('kpi.withLimit')}
          />
        )}
      </div>
      {can('users:read') ? (
        <div className="grid gap-4 xl:grid-cols-[2fr_1fr]">
          <TrafficCard live={live} scope={scope} />
          <TopUsersCard />
        </div>
      ) : (
        <TrafficCard live={live} scope={scope} />
      )}
      <div className="grid gap-4 lg:grid-cols-[1.4fr_1fr]">
        {fleet ? <NodesCard nodes={nodes} /> : <ServerCard node={nodes[0]} />}
        {fleet ? (
          <AttentionCard items={attention} />
        ) : (
          <div className="grid gap-4">
            <AttentionCard items={attention} />
            {can('nodes:write') && <GrowCard onAdd={() => open('add-node')} />}
          </div>
        )}
      </div>
      {fleet && (billing || located) && (
        <div className="grid gap-4 lg:grid-cols-2">
          {located && <CountriesCard nodes={nodes} />}
          {billing && <BillingCard billing={billing} />}
        </div>
      )}
    </div>
  );
}
