import { useTranslation } from 'react-i18next';
import { Download } from 'lucide-react';
import { useState } from 'react';
import { useSearchParams } from 'react-router';

import type { AuditEntry, AuditFilter } from '@/shared/api/types';
import { PageTitle } from '@/shared/components/page-title';
import { formatClock, formatDate } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { auditExportUrl, useAuditLog } from './api';
import { AuditFilters, type AuditParams } from './components/audit-filters';
import { AuditSheet } from './components/audit-sheet';
import { ALERT_ACTIONS, actionLabel, actorLabel, targetLabel, targetType } from './labels';

const DAY = 86_400;

/** Unix seconds at the start of a YYYY-MM-DD date in UTC. */
function dayStart(date: string): number | undefined {
  const ms = Date.parse(`${date}T00:00:00Z`);
  return Number.isNaN(ms) ? undefined : ms / 1000;
}

/** The API filter for the address's filters; "to" includes its whole day. */
export function toFilter(p: AuditParams): AuditFilter {
  const until = p.to ? dayStart(p.to) : undefined;
  return {
    actor: p.actor,
    action: p.action,
    target: p.target,
    since: p.from ? dayStart(p.from) : undefined,
    until: until === undefined ? undefined : until + DAY - 1,
  };
}

function EntryRow({ e, onOpen }: { e: AuditEntry; onOpen: () => void }) {
  const alert = ALERT_ACTIONS.has(e.action);
  return (
    <TableRow className="cursor-pointer" onClick={onOpen}>
      <TableCell className="pl-4 whitespace-nowrap tabular-nums">
        <div className="grid">
          <span>{formatDate(e.at)}</span>
          <span className="text-xs text-muted-foreground">{formatClock(e.at)}</span>
        </div>
      </TableCell>
      <TableCell className={cn('font-mono', e.actor === 'system' && 'text-muted-foreground')}>
        {actorLabel(e)}
      </TableCell>
      <TableCell className={cn(alert && 'text-destructive')}>{actionLabel(e.action)}</TableCell>
      <TableCell className="max-w-56 truncate">
        {e.target && (
          <>
            <span className="text-muted-foreground">{targetType(e.target.type)} </span>
            <span className="font-mono">{targetLabel(e)}</span>
          </>
        )}
      </TableCell>
      <TableCell className="pr-4 font-mono text-muted-foreground">{e.ip}</TableCell>
    </TableRow>
  );
}

/** Who changed what and when, with failed sign-ins and refused requests. */
export function AuditPage() {
  const [params, setParams] = useSearchParams();
  const get = (key: keyof AuditParams) => params.get(key) ?? '';
  const value: AuditParams = {
    actor: get('actor'),
    action: get('action'),
    target: get('target'),
    from: get('from'),
    to: get('to'),
  };
  // Query keys hash by value, so a fresh object each render is the same query.
  const filter = toFilter(value);
  const log = useAuditLog(filter);
  const entries = log.data?.pages.flatMap((p) => p.items) ?? [];
  const [open, setOpen] = useState<AuditEntry>();
  const { t } = useTranslation('audit');

  const set = (key: keyof AuditParams, v: string) =>
    setParams(
      (p) => {
        if (!v || v === 'all') p.delete(key);
        else p.set(key, v);
        return p;
      },
      { replace: true },
    );

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title={t('page.title')}
        summary={t('page.summary')}
        actions={
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="outline">
                <Download />
                {t('page.export')}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem asChild>
                <a href={auditExportUrl(filter, 'csv')} download>
                  CSV
                </a>
              </DropdownMenuItem>
              <DropdownMenuItem asChild>
                <a href={auditExportUrl(filter, 'json')} download>
                  JSON
                </a>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        }
      />
      <AuditFilters
        value={value}
        onChange={set}
        onClear={() => setParams(new URLSearchParams(), { replace: true })}
      />
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            <TableRow>
              <TableHead className="pl-4">{t('col.time')}</TableHead>
              <TableHead>{t('col.actor')}</TableHead>
              <TableHead>{t('col.action')}</TableHead>
              <TableHead>{t('col.target')}</TableHead>
              <TableHead className="pr-4">{t('col.address')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {log.isSuccess && entries.length === 0 && (
              <TableRow>
                <TableCell colSpan={5} className="py-8 text-center text-muted-foreground">
                  {t('page.empty')}
                </TableCell>
              </TableRow>
            )}
            {entries.map((e) => (
              <EntryRow key={e.id} e={e} onOpen={() => setOpen(e)} />
            ))}
          </TableBody>
        </Table>
      </div>
      {log.hasNextPage && (
        <Button
          variant="outline"
          className="w-fit justify-self-center"
          disabled={log.isFetchingNextPage}
          onClick={() => void log.fetchNextPage()}
        >
          {t('page.more')}
        </Button>
      )}
      <AuditSheet entry={open} onClose={() => setOpen(undefined)} />
    </div>
  );
}
