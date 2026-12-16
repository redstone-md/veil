import { useState } from 'react';
import { Link } from 'react-router';

import type { UsageRange } from '../types';
import { formatBytes } from '@/shared/lib/format';
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group';

import { useTopUsers } from '../api';

const SHOWN = 5;

type TopRange = Extract<UsageRange, '24h' | '7d' | '30d'>;

const RANGES: { value: TopRange; label: string }[] = [
  { value: '24h', label: '24 h' },
  { value: '7d', label: '7 days' },
  { value: '30d', label: '30 days' },
];

/** The users who carried the most traffic over a range, each with a bar against the first. */
export function TopUsersCard() {
  const [range, setRange] = useState<TopRange>('30d');
  const top = useTopUsers(range, SHOWN).data?.users;
  const most = top?.[0]?.bytes ?? 0;
  return (
    <Card className="gap-3">
      <CardHeader>
        <CardTitle>Top users</CardTitle>
        <CardAction>
          <ToggleGroup
            type="single"
            variant="outline"
            size="sm"
            aria-label="Top users range"
            value={range}
            onValueChange={(v) => v && setRange(v as TopRange)}
          >
            {RANGES.map((r) => (
              <ToggleGroupItem key={r.value} value={r.value}>
                {r.label}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </CardAction>
      </CardHeader>
      <CardContent>
        {top && top.length === 0 ? (
          <p className="text-sm text-muted-foreground">No traffic in this range.</p>
        ) : (
          <ul className="grid gap-3">
            {(top ?? []).map((u) => (
              <li key={u.id} className="grid gap-1 text-sm">
                <div className="flex justify-between gap-2">
                  <Link
                    to={`/users?user=${encodeURIComponent(u.id)}`}
                    className="truncate hover:underline"
                  >
                    {u.name}
                  </Link>
                  <span className="text-muted-foreground tabular-nums">{formatBytes(u.bytes)}</span>
                </div>
                <div className="h-1 rounded-[1px] bg-border">
                  <div
                    className="h-1 rounded-[1px] bg-chart-2"
                    style={{ width: `${most ? Math.max(2, (u.bytes / most) * 100) : 0}%` }}
                  />
                </div>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}
