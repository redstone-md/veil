import { queryOptions, useQuery } from '@tanstack/react-query';

import { api, json } from '@/shared/api/client';
import { KEYS, LIST_POLL_MS } from '@/shared/api/keys';
import type { FullNode, JoinCommand, JoinedNode, Node } from '@/shared/api/types';
import { useWrite, type WriteOptions } from '@/shared/api/use-write';

const path = (id: string) => `/api/nodes/${encodeURIComponent(id)}`;

const nodesQuery = queryOptions({
  queryKey: KEYS.nodes,
  queryFn: () => api<Node[]>('/api/nodes'),
  refetchInterval: LIST_POLL_MS,
});

/** Joined nodes first, then the ones waiting for their join command to be run. */
export function useNodes() {
  return useQuery(nodesQuery);
}

export const isJoined = (node: Node): node is JoinedNode => node.state !== 'waiting';

/** Whether the caller sees the node in full; workspace admins see only where it is and whether it is up. */
export const isFullNode = (node: Node): node is FullNode => 'traffic' in node;

/** A join command for a new node; the node joins group_id when it connects. */
export function useCreateNode(options?: WriteOptions) {
  return useWrite(
    (body: { name: string; group_id: string }) =>
      api<JoinCommand>('/api/nodes', { method: 'POST', ...json(body) }),
    [KEYS.nodes, KEYS.overview],
    options,
  );
}

/** Sets the groups a joined node serves. */
export function useSetNodeGroups(options?: WriteOptions) {
  return useWrite(
    ({ id, group_ids }: { id: string; group_ids: string[] }) =>
      api<FullNode>(path(id), { method: 'PATCH', ...json({ group_ids }) }),
    [KEYS.nodes, KEYS.groups],
    options,
  );
}

/** A new join command for a waiting node; the one given out before stops working. */
export function useNewJoinCommand() {
  return useWrite(
    (id: string) => api<JoinCommand>(`${path(id)}/join-command`, { method: 'POST' }),
    [KEYS.nodes],
  );
}

export function useDeleteNode() {
  return useWrite(
    (id: string) => api<void>(path(id), { method: 'DELETE' }),
    [KEYS.nodes, KEYS.overview, KEYS.groups],
  );
}
