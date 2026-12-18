import { useTranslation } from 'react-i18next';
import { type ReactNode, useState } from 'react';
import { toast } from 'sonner';

import { useCan } from '@/domains/access/api';
import { useVersion } from '@/domains/overview/api';
import { UsageHistoryCard } from '@/domains/usage/components/usage-history-card';
import type { FullNode, Group, JoinedNode } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { useClock } from '@/shared/lib/clock';
import {
  formatAgo,
  formatBytes,
  formatDate,
  formatNumber,
  formatRate,
  formatSpan,
} from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { isOlder } from '@/shared/lib/version';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { isFullNode, useDeleteNode } from '../api';
import { CommandHistory } from '../control/components/command-history';
import { LogsSheet } from '../control/components/logs-sheet';
import { NodeActions } from '../control/components/node-actions';
import { NodeProfileCard } from '../control/components/node-profile-card';
import { placeOf } from '../details/countries';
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

/**
 * One joined node: what it serves, how busy it is, and what it runs. A
 * workspace admin sees only where it is, whether it is up and its groups.
 */
export function NodeInspector({ node, ...rest }: Props) {
  return isFullNode(node) ? (
    <FullInspector node={node} {...rest} />
  ) : (
    <div className="grid min-w-0 flex-1 content-start gap-4 p-4 md:p-6">
      <NodeTitle node={node} />
      <FactsCard node={node} groups={rest.groups} fleet={rest.fleet} location />
    </div>
  );
}

/** The node's name and whether it is online; `children` adds badges. */
function NodeTitle({ node, children }: { node: JoinedNode; children?: ReactNode }) {
  const { t } = useTranslation('nodes', { keyPrefix: 'inspector' });
  const online = node.state === 'online';
  return (
    <h1 className="flex items-center gap-2 font-mono text-2xl font-semibold">
      {node.name}
      <Badge variant="outline" className={cn(online ? 'text-emerald-400' : 'text-destructive')}>
        {online ? t('online') : t('offline')}
      </Badge>
      {children}
    </h1>
  );
}

/**
 * The node's facts: `lead` first, then when it last polled and joined,
 * with `location` where it is, and in fleet mode the groups it serves.
 */
function FactsCard({
  node,
  groups,
  fleet,
  lead = [],
  location = false,
}: {
  node: JoinedNode;
  groups: Group[];
  fleet: boolean;
  lead?: [string, string][];
  location?: boolean;
}) {
  const { t } = useTranslation('nodes');
  const now = useClock((s) => Math.floor(s / 10) * 10);
  const groupName = new Map(groups.map((g) => [g.id, g.name]));
  const place = placeOf(node);
  const facts: [string, string][] = [
    ...lead,
    [t('facts.lastPoll'), node.last_poll ? formatAgo(node.last_poll, now) : t('facts.never')],
    [t('facts.joined'), formatDate(node.created_at)],
  ];
  if (location && place) facts.push([t('details.location'), place]);
  if (fleet)
    facts.push([t('facts.groups'), node.group_ids.map((g) => groupName.get(g) ?? g).join(', ')]);
  return (
    <Card className="gap-3">
      <CardHeader>
        <CardTitle>{t('inspector.facts')}</CardTitle>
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
  );
}

/** A node the admin sees in full: its load, transports, details and controls. */
function FullInspector({ node, groups, fleet, onRemoved }: Props & { node: FullNode }) {
  const { t } = useTranslation(['nodes', 'common']);
  const [editing, setEditing] = useState(false);
  const [details, setDetails] = useState(false);
  const remove = useDeleteNode();
  const can = useCan();
  const manage = fleet && can('nodes:write');
  const control = can('nodes:manage');
  const [logs, setLogs] = useState(false);
  const panel = useVersion().data?.version;
  const online = node.state === 'online';
  const info = node.info;
  const outdated = info && panel ? isOlder(info.version, panel) : false;
  const lead: [string, string][] = [
    [t('facts.address'), node.remote_addr],
    [t('facts.publicHost'), info?.public_host ?? '—'],
    [
      t('facts.version'),
      info ? `${info.version}${outdated ? ` · ${t('facts.panelIs', { panel })}` : ''}` : '—',
    ],
  ];

  return (
    <div className="grid min-w-0 flex-1 content-start gap-4 p-4 md:p-6">
      <div className="flex flex-wrap items-start gap-3">
        <div className="grid gap-1">
          <NodeTitle node={node}>
            {info?.draining && (
              <Badge variant="outline" className="text-chart-3">
                {t('inspector.draining')}
              </Badge>
            )}
            {outdated && (
              <Badge variant="outline" className="text-chart-3">
                {t('inspector.update')}
              </Badge>
            )}
          </NodeTitle>
          <p className="text-sm text-muted-foreground">
            {info ? t('inspector.up', { span: formatSpan(info.uptime_s) }) : t('inspector.waiting')}
          </p>
        </div>
        <div className="ml-auto flex gap-2">
          {control && <NodeActions node={node} fleet={fleet} onLogs={() => setLogs(true)} />}
          {fleet && control && (
            <Button variant="outline" onClick={() => setDetails(true)}>
              {t('details.title')}
            </Button>
          )}
          {manage && (
            <Button variant="outline" onClick={() => setEditing(true)}>
              {t('facts.groups')}
            </Button>
          )}
          {manage && (
            <Confirm
              trigger={
                <Button variant="outline" className="text-destructive">
                  {t('common:remove')}
                </Button>
              }
              title={t('inspector.removeTitle', { name: node.name })}
              description={t('inspector.removeDescription')}
              action={t('common:remove')}
              onConfirm={() =>
                remove.mutate(node.id, {
                  onSuccess: () => (
                    toast.success(t('inspector.removed', { name: node.name })),
                    onRemoved()
                  ),
                })
              }
            />
          )}
        </div>
      </div>
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Stat
          label={t('inspector.sessions')}
          value={online ? formatNumber(info?.sessions ?? 0) : '—'}
        />
        <Stat label={t('inspector.throughput')} value={online ? formatRate(node.rate_bps) : '—'} />
        <Stat label={t('inspector.month')} value={formatBytes(node.used_month)} />
        <Stat label={t('inspector.uptime')} value={info ? formatSpan(info.uptime_s) : '—'} />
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
            <CardTitle>{t('inspector.transports')}</CardTitle>
          </CardHeader>
          <CardContent className="px-0">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="pl-6">{t('inspector.transport')}</TableHead>
                  <TableHead>{t('inspector.listen')}</TableHead>
                  <TableHead className="pr-6">{t('inspector.sni')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(info?.transports ?? []).map((tr) => (
                  <TableRow key={`${tr.type}-${tr.addr}`}>
                    <TableCell className="pl-6">{tr.type}</TableCell>
                    <TableCell className="font-mono text-xs">{tr.addr}</TableCell>
                    <TableCell className="pr-6 font-mono text-xs text-muted-foreground">
                      {tr.sni ?? tr.path ?? '—'}
                    </TableCell>
                  </TableRow>
                ))}
                {!info?.transports.length && (
                  <TableRow>
                    <TableCell colSpan={3} className="h-20 text-center text-muted-foreground">
                      {t('inspector.noTransports')}
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
        <FactsCard node={node} groups={groups} fleet={fleet} lead={lead} location={!fleet} />
      </div>
      {control && (
        <div className="grid gap-4 xl:grid-cols-[1fr_1.5fr]">
          {fleet && <NodeProfileCard node={node} manage={control} />}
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
