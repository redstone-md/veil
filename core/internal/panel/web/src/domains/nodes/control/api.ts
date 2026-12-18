import { useQuery } from '@tanstack/react-query';

import { api, json } from '@/shared/api/client';
import { KEYS, LIST_POLL_MS } from '@/shared/api/keys';
import type { JoinedNode } from '@/shared/api/types';
import { useWrite, type WriteOptions } from '@/shared/api/use-write';

import type { BulkResult, CommandKind, NodeCommand, NodeProfile, ProfileBody } from './types';

const PROFILES = '/api/node-profiles';
const nodePath = (id: string) => `/api/nodes/${encodeURIComponent(id)}`;
/** Commands are answered at the node's next poll, every 5 s. */
const COMMAND_POLL_MS = 2_000;

export function useProfiles() {
  return useQuery({
    queryKey: KEYS.profiles,
    queryFn: () => api<NodeProfile[]>(PROFILES),
    refetchInterval: LIST_POLL_MS,
  });
}

export function useCreateProfile(options?: WriteOptions) {
  return useWrite(
    (body: ProfileBody) => api<NodeProfile>(PROFILES, { method: 'POST', ...json(body) }),
    [KEYS.profiles],
    options,
  );
}

export function useUpdateProfile(options?: WriteOptions) {
  return useWrite(
    ({ id, ...body }: ProfileBody & { id: string }) =>
      api<NodeProfile>(`${PROFILES}/${encodeURIComponent(id)}`, { method: 'PATCH', ...json(body) }),
    [KEYS.profiles, KEYS.nodes],
    options,
  );
}

export function useDeleteProfile() {
  return useWrite(
    (id: string) => api<void>(`${PROFILES}/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    [KEYS.profiles],
  );
}

/** Assigns a profile to a node; null for none. */
export function useSetNodeProfile() {
  return useWrite(
    ({ id, profile_id }: { id: string; profile_id: string | null }) =>
      api<JoinedNode>(`${nodePath(id)}/profile`, { method: 'PUT', ...json({ profile_id }) }),
    [KEYS.nodes, KEYS.profiles],
  );
}

/** A node's newest commands, refreshed quickly while one is waiting. */
export function useCommands(nodeId: string) {
  return useQuery({
    queryKey: [...KEYS.commands, nodeId],
    queryFn: () => api<NodeCommand[]>(`${nodePath(nodeId)}/commands`),
    refetchInterval: (q) =>
      q.state.data?.some((c) => c.status === 'queued' || c.status === 'delivered')
        ? COMMAND_POLL_MS
        : LIST_POLL_MS,
  });
}

/** One command with its output, polled until the node answers. */
export function useCommand(nodeId: string, id: string | undefined) {
  return useQuery({
    queryKey: [...KEYS.commands, nodeId, id],
    queryFn: () => api<NodeCommand>(`${nodePath(nodeId)}/commands/${encodeURIComponent(id ?? '')}`),
    enabled: id !== undefined,
    refetchInterval: (q) =>
      q.state.data && q.state.data.status !== 'queued' && q.state.data.status !== 'delivered'
        ? false
        : COMMAND_POLL_MS,
  });
}

export function useQueueCommand(options?: WriteOptions) {
  return useWrite(
    ({ id, kind, lines }: { id: string; kind: CommandKind; lines?: number }) =>
      api<NodeCommand>(`${nodePath(id)}/commands`, { method: 'POST', ...json({ kind, lines }) }),
    [KEYS.commands],
    options,
  );
}

export function useBulkCommand() {
  return useWrite(
    (body: { kind: CommandKind; node_ids: string[] }) =>
      api<{ results: BulkResult[] }>('/api/nodes/commands', { method: 'POST', ...json(body) }),
    [KEYS.commands],
  );
}
