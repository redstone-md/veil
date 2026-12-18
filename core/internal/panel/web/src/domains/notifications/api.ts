import { useQuery } from '@tanstack/react-query';

import { api, json } from '@/shared/api/client';
import { KEYS, LIST_POLL_MS } from '@/shared/api/keys';
import { useWrite, type WriteOptions } from '@/shared/api/use-write';

import type { Attempt, Channel, ChannelBody, EventType, NotifySettings } from './types';

const BASE = '/api/notifications';
const channelPath = (id: string) => `${BASE}/channels/${encodeURIComponent(id)}`;

export function useChannels() {
  return useQuery({
    queryKey: KEYS.channels,
    queryFn: () => api<Channel[]>(`${BASE}/channels`),
    refetchInterval: LIST_POLL_MS,
  });
}

/** The event types, fixed for a given panel build. */
export function useEventTypes() {
  return useQuery({
    queryKey: [...KEYS.channels, 'events'],
    queryFn: () => api<EventType[]>(`${BASE}/events`),
    staleTime: Infinity,
  });
}

/** A channel's latest delivery attempts, newest first, while `id` is set. */
export function useAttempts(id: string | undefined) {
  return useQuery({
    queryKey: [...KEYS.channels, id, 'attempts'],
    queryFn: () => api<Attempt[]>(`${channelPath(id ?? '')}/attempts`),
    enabled: id !== undefined,
    refetchInterval: LIST_POLL_MS,
  });
}

export function useCreateChannel(options?: WriteOptions) {
  return useWrite(
    (body: ChannelBody) => api<Channel>(`${BASE}/channels`, { method: 'POST', ...json(body) }),
    [KEYS.channels],
    options,
  );
}

export function usePatchChannel(options?: WriteOptions) {
  return useWrite(
    ({ id, ...body }: ChannelBody & { id: string }) =>
      api<Channel>(channelPath(id), { method: 'PATCH', ...json(body) }),
    [KEYS.channels],
    options,
  );
}

export function useDeleteChannel() {
  return useWrite(
    (id: string) => api<void>(channelPath(id), { method: 'DELETE' }),
    [KEYS.channels],
  );
}

/** A new webhook signing secret; the answer carries it once. */
export function useRotateSecret() {
  return useWrite(
    (id: string) => api<Channel>(`${channelPath(id)}/secret`, { method: 'POST', ...json({}) }),
    [KEYS.channels],
  );
}

/** Sends a test event now and answers how each destination took it. */
export function useTestChannel() {
  return useWrite(
    (id: string) =>
      api<{ attempts: Attempt[] }>(`${channelPath(id)}/test`, { method: 'POST', ...json({}) }),
    [KEYS.channels],
  );
}

export function useNotifySettings() {
  return useQuery({
    queryKey: [...KEYS.channels, 'settings'],
    queryFn: () => api<NotifySettings>(`${BASE}/settings`),
  });
}

export function useSetNotifySettings(options?: WriteOptions) {
  return useWrite(
    (body: NotifySettings) =>
      api<NotifySettings>(`${BASE}/settings`, { method: 'PUT', ...json(body) }),
    [KEYS.channels],
    options,
  );
}
