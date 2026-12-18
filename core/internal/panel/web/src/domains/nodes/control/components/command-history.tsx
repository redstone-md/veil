import { useTranslation } from 'react-i18next';
import { useClock } from '@/shared/lib/clock';
import { formatAgo } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Badge } from '@/shared/ui/badge';
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { useCommands } from '../api';
import { commandLabel, commandStatusLabel, COMMAND_STATUS_TONE } from '../labels';

/** The node's latest commands and what became of them. */
export function CommandHistory({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('nodes', { keyPrefix: 'command' });
  const commands = useCommands(nodeId).data;
  const now = useClock((s) => Math.floor(s / 10) * 10);
  if (!commands?.length) return null;
  return (
    <Card className="gap-2">
      <CardHeader>
        <CardTitle>{t('history')}</CardTitle>
      </CardHeader>
      <CardContent className="px-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="pl-6">{t('command')}</TableHead>
              <TableHead>{t('statusCol')}</TableHead>
              <TableHead>{t('by')}</TableHead>
              <TableHead className="pr-6 text-right">{t('sent')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {commands.map((c) => (
              <TableRow key={c.id}>
                <TableCell className="pl-6">{commandLabel(c.kind)}</TableCell>
                <TableCell className="max-w-72">
                  <Badge variant="outline" className={cn(COMMAND_STATUS_TONE[c.status])}>
                    {commandStatusLabel(c.status)}
                  </Badge>
                  {c.error && (
                    <p className="mt-1 truncate text-xs text-destructive" title={c.error}>
                      {c.error}
                    </p>
                  )}
                </TableCell>
                <TableCell className="text-muted-foreground">{c.created_by || '—'}</TableCell>
                <TableCell className="pr-6 text-right text-muted-foreground tabular-nums">
                  {formatAgo(c.created_at, now)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  );
}
