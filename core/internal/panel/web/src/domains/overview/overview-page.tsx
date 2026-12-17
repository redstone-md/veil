import { useMode } from '@/app/mode';
import { useCan } from '@/domains/access/api';
import { isJoined, useNodes } from '@/domains/nodes/api';
import { useFleetBilling, useSeesCosts } from '@/domains/nodes/details/api';
import { TopUsersCard } from '@/domains/usage/components/top-users-card';
import { useUsers } from '@/domains/users/api';
import { KpiCard } from '@/shared/components/kpi-card';
import { PageTitle } from '@/shared/components/page-title';
import { useClock } from '@/shared/lib/clock';
import { bytesParts, monthName, plural } from '@/shared/lib/format';
import { useUi } from '@/shared/state/ui';
import { Skeleton } from '@/shared/ui/skeleton';

import { useOverview, useVersion } from './api';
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
  const overview = useOverview().data;
  const nodes = (useNodes().data ?? []).filter(isJoined);
  const users = useUsers().data ?? [];
  const version = useVersion().data?.version;
  const now = useClock((t) => Math.floor(t / 60) * 60);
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

  const month = bytesParts(overview.bytes_used_month);
  const rate = overview.rate_bps / 1e6;
  const attention = attentionItems(nodes, users, version, now);
  const atLimit = `${plural(overview.users_at_quota, 'user')} at their limit`;
  const summary = fleet
    ? `${overview.nodes_online} of ${plural(nodes.length, 'node')} online · ${atLimit}`
    : `${plural(overview.users_active, 'active user')} · ${atLimit}`;

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle title="Overview" summary={summary} />
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <KpiCard
          live
          label="Throughput now"
          value={rate}
          decimals={2}
          unit="MB/s"
          foot={
            fleet
              ? `${plural(overview.nodes_online, 'online node')}, every 5 s`
              : 'Updated every 5 s'
          }
        />
        <KpiCard
          label="Active users"
          value={overview.users_active}
          foot={`of ${overview.users_total.toLocaleString('en-US')} users${overview.users_on_hold ? ` · ${overview.users_on_hold.toLocaleString('en-US')} on hold` : ''}`}
        />
        <KpiCard
          label={`Traffic in ${monthName(now)}`}
          value={Number(month.value)}
          decimals={month.value.includes('.') ? month.value.split('.')[1]?.length : 0}
          unit={month.unit}
          foot={fleet ? 'All users across all nodes, since the 1st' : 'All users, since the 1st'}
        />
        {fleet ? (
          <KpiCard
            label="Nodes online"
            value={overview.nodes_online}
            unit={`of ${nodes.length}`}
            foot={
              overview.nodes_online < nodes.length
                ? 'Some nodes are not answering'
                : 'Every node is answering'
            }
          />
        ) : (
          <KpiCard
            label="Users at their limit"
            value={overview.users_at_quota}
            unit={`of ${overview.users_with_quota}`}
            foot="Users with a traffic limit"
          />
        )}
      </div>
      {can('users:read') ? (
        <div className="grid gap-4 xl:grid-cols-[2fr_1fr]">
          <TrafficCard live={overview.rate_series} scope={fleet ? 'All nodes' : 'This server'} />
          <TopUsersCard />
        </div>
      ) : (
        <TrafficCard live={overview.rate_series} scope={fleet ? 'All nodes' : 'This server'} />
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
      {fleet && (billing || nodes.some((n) => n.country)) && (
        <div className="grid gap-4 lg:grid-cols-2">
          {nodes.some((n) => n.country) && <CountriesCard nodes={nodes} />}
          {billing && <BillingCard billing={billing} />}
        </div>
      )}
    </div>
  );
}
