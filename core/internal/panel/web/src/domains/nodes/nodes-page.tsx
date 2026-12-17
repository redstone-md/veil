import { useTranslation } from 'react-i18next';
import { Server } from 'lucide-react';
import { useSearchParams } from 'react-router';

import { useMode } from '@/app/mode';
import { useCan } from '@/domains/access/api';
import { useGroups } from '@/domains/groups/api';
import { useUi } from '@/shared/state/ui';
import { Button } from '@/shared/ui/button';
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/shared/ui/empty';
import { Skeleton } from '@/shared/ui/skeleton';

import { isJoined, useNodes } from './api';
import { useFleetBilling, useSeesCosts } from './details/api';
import { FleetCosts } from './details/fleet-costs';
import { NodeInspector } from './components/node-inspector';
import { NodeList } from './components/node-list';
import { WaitingNodeView } from './components/waiting-node';

/** The node list beside the chosen node; a single-server panel shows only its server. */
export function NodesPage() {
  const { t } = useTranslation('nodes', { keyPrefix: 'page' });
  const can = useCan();
  const fleet = useMode() === 'fleet';
  const nodes = useNodes().data;
  const groups = useGroups().data ?? [];
  const open = useUi((s) => s.open);
  const [params, setParams] = useSearchParams();
  const seesCosts = useSeesCosts();
  const billing = useFleetBilling(fleet && seesCosts).data;

  if (!nodes) return <Skeleton className="m-6 h-96" />;
  if (nodes.length === 0) {
    return (
      <Empty className="m-6 border">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <Server />
          </EmptyMedia>
          <EmptyTitle>{t('emptyTitle')}</EmptyTitle>
          <EmptyDescription>{t('emptyDescription')}</EmptyDescription>
        </EmptyHeader>
        {can('nodes:write') && (
          <EmptyContent>
            <Button onClick={() => open('add-node')}>{t('addServer')}</Button>
          </EmptyContent>
        )}
      </Empty>
    );
  }

  const chosenId = params.get('node') ?? nodes[0]?.id;
  const chosen = nodes.find((n) => n.id === chosenId) ?? nodes[0];
  const select = (id: string) => setParams({ node: id }, { replace: true });
  const cleared = () => setParams({}, { replace: true });
  const showList = fleet || nodes.length > 1;

  return (
    <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
      {showList && (
        <NodeList
          nodes={nodes}
          selected={chosen?.id}
          onSelect={select}
          bulk={fleet && can('nodes:manage')}
          footer={
            billing && (
              <div className="mt-auto grid gap-2 border-t pt-3">
                <span className="text-xs text-muted-foreground">{t('fleetCost')}</span>
                <FleetCosts costs={billing.costs} />
              </div>
            )
          }
        />
      )}
      {chosen && isJoined(chosen) && (
        <NodeInspector node={chosen} groups={groups} fleet={fleet} onRemoved={cleared} />
      )}
      {chosen && !isJoined(chosen) && <WaitingNodeView node={chosen} onRemoved={cleared} />}
    </div>
  );
}
