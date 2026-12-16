import type { RatePoint } from '@/shared/api/types';

// Usage history (core/internal/panel/usage_api.go).

export type UsageScope = 'fleet' | 'node' | 'user';
export type UsageRange = '24h' | '7d' | '30d' | '90d' | '365d';

/** Bytes counted in the bucket that starts at t (unix seconds, UTC). */
export type UsageBucket = { t: number; bytes: number };

/** GET /api/usage: buckets of `step` seconds, oldest first; rate only for the fleet and nodes over 24h. */
export type Usage = {
  scope: UsageScope;
  id?: string;
  range: UsageRange;
  step: number;
  series: UsageBucket[];
  total_bytes: number;
  rate?: RatePoint[];
};

export type UserUsage = { id: string; name: string; bytes: number };

/** GET /api/usage/top: the users with the most traffic over a range, most first. */
export type TopUsers = { range: UsageRange; users: UserUsage[] };
