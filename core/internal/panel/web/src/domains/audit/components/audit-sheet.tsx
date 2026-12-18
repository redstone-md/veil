import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';

import type { AuditEntry } from '@/shared/api/types';
import { formatClock, formatDate } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Button } from '@/shared/ui/button';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/shared/ui/sheet';

import { i18n } from '@/shared/i18n';

import { actionLabel, actorLabel, targetType } from '../labels';

type Change = { from: unknown; to: unknown } | true;

/** A detail value as text: lists joined, nothing as a dash. */
function show(v: unknown): string {
  if (v === null || v === undefined || v === '') return '—';
  if (Array.isArray(v)) return v.length === 0 ? '—' : v.map(show).join(', ');
  return typeof v === 'string' ? v : JSON.stringify(v);
}

/** A fact row: label, value, and whether the value is code-like (IDs, addresses). */
type Fact = [string, string, boolean?];

function Facts({ rows }: { rows: Fact[] }) {
  return (
    <dl className="grid gap-2 text-sm">
      {rows.map(([k, v, mono]) => (
        <div key={k} className="flex justify-between gap-4">
          <dt className="text-muted-foreground">{k}</dt>
          <dd className={cn('min-w-0 text-right break-all', mono && 'font-mono')}>{v}</dd>
        </div>
      ))}
    </dl>
  );
}

function Changes({ changes }: { changes: Record<string, Change> }) {
  return (
    <ul className="grid gap-2 text-sm">
      {Object.entries(changes).map(([field, c]) => (
        <li key={field} className="grid gap-0.5">
          <span className="font-mono text-xs text-muted-foreground">{field}</span>
          {c === true ? (
            <span>{i18n.t('audit:sheet.changed')}</span>
          ) : (
            <span className="break-all">
              {show(c.from)} <span className="text-muted-foreground">→</span> {show(c.to)}
            </span>
          )}
        </li>
      ))}
    </ul>
  );
}

function entryFacts(e: AuditEntry): Fact[] {
  const t = i18n.getFixedT(null, 'audit');
  const rows: Fact[] = [
    [t('sheet.time'), `${formatDate(e.at)}, ${formatClock(e.at)}`],
    [t('col.actor'), actorLabel(e)],
  ];
  if (e.token) rows.push([t('sheet.tokenId'), e.token.id, true]);
  rows.push([t('col.address'), e.ip || '—', true]);
  if (e.target) {
    rows.push([t('col.target'), `${targetType(e.target.type)} ${e.target.label ?? ''}`.trim()]);
    if (e.target.id) rows.push([t('sheet.targetId'), e.target.id, true]);
  }
  return rows;
}

/** One audit entry in full: who, when, from where, and what changed. */
export function AuditSheet({ entry, onClose }: { entry?: AuditEntry; onClose: () => void }) {
  const { t } = useTranslation('audit');
  const { changes, ...rest } = (entry?.detail ?? {}) as { changes?: Record<string, Change> };
  return (
    <Sheet open={entry !== undefined} onOpenChange={(next) => !next && onClose()}>
      <SheetContent className="w-full gap-0 sm:max-w-md">
        {entry && (
          <>
            <SheetHeader className="border-b">
              <SheetTitle>{actionLabel(entry.action)}</SheetTitle>
              <SheetDescription className="font-mono">{entry.action}</SheetDescription>
            </SheetHeader>
            <div className="grid flex-1 content-start gap-6 overflow-y-auto p-4">
              <Facts rows={entryFacts(entry)} />
              {changes && (
                <section className="grid gap-3">
                  <h3 className="text-sm font-medium">{t('sheet.changes')}</h3>
                  <Changes changes={changes} />
                </section>
              )}
              {Object.keys(rest).length > 0 && (
                <section className="grid gap-3">
                  <h3 className="text-sm font-medium">{t('sheet.details')}</h3>
                  <Facts rows={Object.entries(rest).map(([k, v]) => [k, show(v)])} />
                </section>
              )}
            </div>
            {entry.target?.id && (
              <SheetFooter className="border-t">
                <Button variant="outline" asChild>
                  <Link
                    to={`/audit?target=${encodeURIComponent(entry.target.id)}`}
                    onClick={onClose}
                  >
                    {t('sheet.allFor', { type: targetType(entry.target.type) })}
                  </Link>
                </Button>
              </SheetFooter>
            )}
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}
