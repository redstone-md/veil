import { useQuery } from '@tanstack/react-query';

import { useCan, useMe } from '@/domains/access/api';
import { api, json } from '@/shared/api/client';
import { KEYS, LIST_POLL_MS } from '@/shared/api/keys';
import type { FleetBilling, JoinedNode, NodeDetailsBody } from '@/shared/api/types';
import { useWrite, type WriteOptions } from '@/shared/api/use-write';

/** Replaces a node's location, traffic cap, multiplier and billing details. */
export function useSetNodeDetails(options?: WriteOptions) {
  return useWrite(
    ({ id, body }: { id: string; body: NodeDetailsBody }) =>
      api<JoinedNode>(`/api/nodes/${encodeURIComponent(id)}/details`, {
        method: 'PUT',
        ...json(body),
      }),
    [KEYS.nodes, KEYS.billing],
    options,
  );
}

/**
 * Whether the admin may see what nodes cost: a panel-wide reader of nodes.
 * Workspace admins share the nodes but not their bills.
 */
export function useSeesCosts(): boolean {
  const can = useCan();
  const me = useMe().data;
  return !!me && !me.workspace_admin && can('nodes:read');
}

/** The fleet's monthly cost per currency and the renewals due within 7 days. */
export function useFleetBilling(enabled: boolean) {
  return useQuery({
    queryKey: KEYS.billing,
    queryFn: () => api<FleetBilling>('/api/nodes/billing'),
    refetchInterval: LIST_POLL_MS,
    enabled,
  });
}
