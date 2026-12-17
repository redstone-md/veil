import { useState } from 'react';
import { toast } from 'sonner';

import { useCan, useMe } from '@/domains/access/api';
import { useVersion } from '@/domains/overview/api';
import { UsageHistoryCard } from '@/domains/usage/components/usage-history-card';
import type { Group, JoinedNode } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { useClock } from '@/shared/lib/clock';
import { formatAgo, formatBytes, formatDate, formatRate, formatSpan } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { isOlder } from '@/shared/lib/version';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { useDeleteNode } from '../api';
import { CommandHistory } from '../control/components/command-history';
import { LogsSheet } from '../control/components/logs-sheet';
import { NodeActions } from '../control/components/node-actions';
import { NodeProfileCard } from '../control/components/node-profile-card';
import { countryName, flag } from '../details/countries';
import { NodeDetailsCard } from '../details/node-details-card';
import { NodeDetailsDialog } from '../details/node-details-dialog';
import { NodeGroupsDialog } from './node-groups-dialog';

function Stat({ label, value, foot }: { label: string; value: string; foot?: string }) {
  return (
    <Card className="gap-1 py-4">
      <CardContent className="grid gap-1 px-4">
        <span className="text-xs text-muted-foreground">{label}</span>
        <span className="text-2xl font-semibold tabular-nums">{value}</span>
        {foot && <span className="text-xs text-muted-foreground">{foot}</span>}
      </CardContent>
    </Card>
  );
}

type Props = { node: JoinedNode; groups: Group[]; fleet: boolean; onRemoved: () => void };

/** One joined node: what it serves, how busy it is, and what it runs. */
export function NodeInspector({ node, groups, fleet, onRemoved }: Props) {
  const [editing, setEditing] = useState(false);
  const [details, setDetails] = useState(false);
  const remove = useDeleteNode();
  const can = useCan();
  const manage = fleet && can('nodes:write');
  const control = can('nodes:manage');
  // Profiles are panel infrastructure, outside what a workspace admin reads.
  const workspaceAdmin = useMe().data?.workspace_admin ?? false;
  const [logs, setLogs] = useState(false);
  const panel = useVersion().data?.version;
  const now = useClock((t) => Math.floor(t / 10) * 10);
  const online = node.state === 'online';
  const info = node.info;
  const outdated = info && panel ? isOlder(info.version, panel) : false;
  const groupName = new Map(groups.map((g) => [g.id, g.name]));
  const facts: [string, string][] = [
    ['Address', node.remote_addr],
    ['Public host', info?.public_host ?? '—'],
    ['Version', info ? `${info.version}${outdated ? ` · panel is ${panel}` : ''}` : '—'],
    ['Last poll', node.last_poll ? formatAgo(node.last_poll, now) : 'never'],
    ['Joined', formatDate(node.created_at)],
    ...(!fleet && node.country
      ? ([['Country', `${flag(node.country)} ${countryName(node.country)}`]] as [string, string][])
      : []),
    ...(fleet
      ? ([['Groups', node.group_ids.map((g) => groupName.get(g) ?? g).join(', ')]] as [
          string,
          string,
        ][])
      : []),
  ];

  return (
    <div className="grid min-w-0 flex-1 content-start gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-start gap-3">
        <div className="grid gap-1">
          <h1 className="flex items-center gap-2 font-mono text-2xl font-semibold">
            {node.name}
            <Badge
              variant="outline"
              className={cn(online ? 'text-emerald-400' : 'text-destructive')}
            >
              {online ? 'Online' : 'Offline'}
            </Badge>
            {info?.draining && (
              <Badge variant="outline" className="text-chart-3">
                Draining
              </Badge>
            )}
            {outdated && (
              <Badge variant="outline" className="text-chart-3">
                Update available
              </Badge>
            )}
          </h1>
          <p className="text-sm text-muted-foreground">
            {info ? `Up ${formatSpan(info.uptime_s)}` : 'Waiting for its first report'}
          </p>
        </div>
        <div className="ml-auto flex gap-2">
          {control && <NodeActions node={node} fleet={fleet} onLogs={() => setLogs(true)} />}
          {fleet && control && !workspaceAdmin && (
            <Button variant="outline" onClick={() => setDetails(true)}>
              Details
            </Button>
          )}
          {manage && (
            <Button variant="outline" onClick={() => setEditing(true)}>
              Groups
            </Button>
          )}
          {manage && (
            <Confirm
              trigger={
                <Button variant="outline" className="text-destructive">
                  Remove
                </Button>
              }
              title={`Remove ${node.name}?`}
              description="Users stop getting this node in their links. The server itself keeps running until you stop it."
              action="Remove"
              onConfirm={() =>
                remove.mutate(node.id, {
                  onSuccess: () => (toast.success(`${node.name} removed`), onRemoved()),
                })
              }
            />
          )}
        </div>
      </div>
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Stat label="Sessions" value={online ? String(info?.sessions ?? 0) : '—'} />
        <Stat label="Throughput now" value={online ? formatRate(node.rate_bps) : '—'} />
        <Stat label="Traffic this month" value={formatBytes(node.used_month)} />
        <Stat label="Uptime" value={info ? formatSpan(info.uptime_s) : '—'} />
      </div>
      {fleet ? (
        <div className="grid gap-4 xl:grid-cols-[2fr_1fr]">
          <UsageHistoryCard scope="node" id={node.id} />
          <NodeDetailsCard node={node} />
        </div>
      ) : (
        <UsageHistoryCard scope="node" id={node.id} />
      )}
      <div className="grid gap-4 xl:grid-cols-[1.5fr_1fr]">
        <Card className="gap-2">
          <CardHeader>
            <CardTitle>Transports</CardTitle>
          </CardHeader>
          <CardContent className="px-0">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="pl-6">Transport</TableHead>
                  <TableHead>Listen</TableHead>
                  <TableHead className="pr-6">SNI or path</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(info?.transports ?? []).map((t) => (
                  <TableRow key={`${t.type}-${t.addr}`}>
                    <TableCell className="pl-6">{t.type}</TableCell>
                    <TableCell className="font-mono text-xs">{t.addr}</TableCell>
                    <TableCell className="pr-6 font-mono text-xs text-muted-foreground">
                      {t.sni ?? t.path ?? '—'}
                    </TableCell>
                  </TableRow>
                ))}
                {!info?.transports.length && (
                  <TableRow>
                    <TableCell colSpan={3} className="h-20 text-center text-muted-foreground">
                      Reported after the node's first poll.
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
        <Card className="gap-3">
          <CardHeader>
            <CardTitle>Node facts</CardTitle>
          </CardHeader>
          <CardContent>
            <dl className="grid gap-2 text-sm">
              {facts.map(([k, v]) => (
                <div key={k} className="flex justify-between gap-4">
                  <dt className="text-muted-foreground">{k}</dt>
                  <dd className="truncate text-right">{v}</dd>
                </div>
              ))}
            </dl>
          </CardContent>
        </Card>
      </div>
      {control && (
        <div className="grid gap-4 xl:grid-cols-[1fr_1.5fr]">
          {fleet && !workspaceAdmin && <NodeProfileCard node={node} manage={control} />}
          <CommandHistory nodeId={node.id} />
        </div>
      )}
      {control && <LogsSheet node={node} open={logs} onOpenChange={setLogs} />}
      {details && <NodeDetailsDialog node={node} open onOpenChange={setDetails} />}
      {fleet && (
        <NodeGroupsDialog node={node} groups={groups} open={editing} onOpenChange={setEditing} />
      )}
    </div>
  );
}
