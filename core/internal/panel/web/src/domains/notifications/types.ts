import type { Language } from '@/shared/i18n';

// Notifications (core/internal/panel/notifications_api.go, notify/events.go).

export type ChannelKind = 'webhook' | 'telegram';

/** One delivery attempt; status_code is absent when no answer came back. */
export type Attempt = {
  at: number;
  event_id: string;
  event_type: string;
  target?: string;
  ok: boolean;
  status_code?: number;
  error?: string;
  duration_ms: number;
};

/** A webhook or a Telegram bot with its chats. `secret` comes only once, when a webhook is created or its secret rotated. */
export type Channel = {
  id: string;
  kind: ChannelKind;
  name: string;
  url?: string;
  chat_ids?: string[];
  allow_private: boolean;
  /** Event types; empty means every event. */
  events: string[];
  enabled: boolean;
  /** The language of a Telegram channel's messages. */
  language?: Language;
  created_at: number;
  last?: Attempt;
  secret?: string;
};

/** POST /api/notifications/channels, and PATCH with the fields that change. */
export type ChannelBody = {
  kind?: ChannelKind;
  name?: string;
  url?: string;
  chat_ids?: string[];
  allow_private?: boolean;
  events?: string[];
  enabled?: boolean;
  bot_token?: string;
  language?: Language;
};

export type EventDomain = 'user' | 'node' | 'admin' | 'panel';

/** GET /api/notifications/events: what a channel can subscribe to. */
export type EventType = { type: string; domain: EventDomain };

/** GET and PUT /api/notifications/settings; on PUT a zero keeps the value. */
export type NotifySettings = {
  expiry_warning_days: number;
  quota_warning_percent: number;
  node_offline_minutes: number;
};
