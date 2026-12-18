import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';

import { isFullNode } from '@/domains/nodes/api';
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
  const { t } = useTranslation('overview');
  if (!node) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>{t('server.none')}</CardTitle>
          <CardDescription>{t('server.noneHint')}</CardDescription>
        </CardHeader>
      </Card>
    );
  }
  const online = node.state === 'online';
  // A workspace admin sees only whether the server is up.
  const facts: [string, string][] = isFullNode(node)
    ? [
        [t('server.address'), node.info?.public_host ?? node.remote_addr],
        [t('server.version'), node.info?.version ?? t('server.unknown')],
        [t('server.uptime'), node.info ? formatSpan(node.info.uptime_s) : '—'],
        [t('server.transports'), node.info?.transports.map((x) => x.type).join(', ') || '—'],
      ]
    : [];
  return (
    <Card className="gap-3">
      <CardHeader>
        <CardTitle className="font-mono">{node.name}</CardTitle>
        <CardDescription className={cn(online ? 'text-emerald-400' : 'text-destructive')}>
          {online ? t('nodes.online') : t('nodes.offline')}
        </CardDescription>
        <CardAction>
          <Button asChild variant="outline" size="sm">
            <Link to="/nodes">{t('server.status')}</Link>
          </Button>
        </CardAction>
      </CardHeader>
      {facts.length > 0 && (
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
      )}
    </Card>
  );
}

/** Tells a single-server operator what adding a second server changes. */
export function GrowCard({ onAdd }: { onAdd: () => void }) {
  const { t } = useTranslation('overview');
  return (
    <Card className="gap-3 border-dashed">
      <CardHeader>
        <CardTitle>{t('grow.title')}</CardTitle>
        <CardDescription>{t('grow.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <Button variant="outline" onClick={onAdd}>
          {t('grow.add')}
        </Button>
      </CardContent>
    </Card>
  );
}
