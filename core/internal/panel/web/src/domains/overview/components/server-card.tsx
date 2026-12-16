import { Link } from 'react-router';

import type { JoinedNode } from '@/shared/api/types';
import { formatSpan } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Button } from '@/shared/ui/button';
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/shared/ui/card';

/** The one server of a single-server panel, in place of the node list. */
export function ServerCard({ node }: { node?: JoinedNode }) {
  if (!node) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>No server yet</CardTitle>
          <CardDescription>
            Add the server users connect to. The panel gives you one command to run on it.
          </CardDescription>
        </CardHeader>
      </Card>
    );
  }
  const online = node.state === 'online';
  const facts: [string, string][] = [
    ['Address', node.info?.public_host ?? node.remote_addr],
    ['Version', node.info?.version ?? 'unknown'],
    ['Uptime', node.info ? formatSpan(node.info.uptime_s) : '—'],
    ['Transports', node.info?.transports.map((t) => t.type).join(', ') || '—'],
  ];
  return (
    <Card className="gap-3">
      <CardHeader>
        <CardTitle className="font-mono">{node.name}</CardTitle>
        <CardDescription className={cn(online ? 'text-emerald-400' : 'text-destructive')}>
          {online ? 'Online' : 'Offline'}
        </CardDescription>
        <CardAction>
          <Button asChild variant="outline" size="sm">
            <Link to="/nodes">Status</Link>
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent>
        <dl className="grid gap-2 text-sm">
          {facts.map(([k, v]) => (
            <div key={k} className="flex justify-between gap-4">
              <dt className="text-muted-foreground">{k}</dt>
              <dd className="truncate">{v}</dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  );
}

/** Tells a single-server operator what adding a second server changes. */
export function GrowCard({ onAdd }: { onAdd: () => void }) {
  return (
    <Card className="gap-3 border-dashed">
      <CardHeader>
        <CardTitle>Grow when you need to</CardTitle>
        <CardDescription>
          A second server turns on the fleet view: node list, groups and per-node traffic. Users
          keep their links; new nodes are added to them.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <Button variant="outline" onClick={onAdd}>
          Add a second server
        </Button>
      </CardContent>
    </Card>
  );
}
