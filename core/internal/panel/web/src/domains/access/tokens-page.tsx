import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

import type { ApiToken } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { PageTitle } from '@/shared/components/page-title';
import { useClock } from '@/shared/lib/clock';
import { i18n } from '@/shared/i18n';
import { expiryNote, formatAgo, formatDate } from '@/shared/lib/format';
import { cn } from '@/shared/lib/utils';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { useRevokeToken, useTokens } from './api';
import { NewTokenDialog } from './components/new-token-dialog';

/** Scopes past this many fold into a count. */
const SHOWN_SCOPES = 3;

function Scopes({ scopes }: { scopes: ApiToken['scopes'] }) {
  const shown = scopes.slice(0, SHOWN_SCOPES);
  return (
    <div className="flex flex-wrap gap-1">
      {shown.map((s) => (
        <Badge key={s} variant="outline" className="font-mono">
          {s}
        </Badge>
      ))}
      {scopes.length > shown.length && (
        <Badge variant="secondary" title={scopes.slice(SHOWN_SCOPES).join(', ')}>
          +{scopes.length - shown.length}
        </Badge>
      )}
    </div>
  );
}

function Expiry({ at, now }: { at?: number; now: number }) {
  if (!at) return <span className="text-muted-foreground">{i18n.t('common:never')}</span>;
  const note = expiryNote(at, now);
  return (
    <span
      className={cn(
        note?.tone === 'bad' && 'text-destructive',
        note?.tone === 'warn' && 'text-chart-3',
      )}
    >
      {note && at <= now ? i18n.t('common:status.expired') : formatDate(at)}
    </span>
  );
}

/** Tokens programs use to call the API, each acting for the admin who made it. */
export function TokensPage() {
  const tokens = useTokens().data ?? [];
  const revoke = useRevokeToken();
  const now = useClock((s) => Math.floor(s / 60) * 60);
  const [adding, setAdding] = useState(false);
  const { t } = useTranslation('access', { keyPrefix: 'tokens' });

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title={t('title')}
        count={String(tokens.length)}
        summary={t('summary')}
        actions={<Button onClick={() => setAdding(true)}>{t('new')}</Button>}
      />
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            <TableRow>
              <TableHead className="pl-4">{t('col.token')}</TableHead>
              <TableHead>{t('col.scopes')}</TableHead>
              <TableHead>{t('col.createdBy')}</TableHead>
              <TableHead>{t('col.lastUsed')}</TableHead>
              <TableHead>{t('col.expires')}</TableHead>
              <TableHead className="pr-4" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {tokens.length === 0 && (
              <TableRow>
                <TableCell colSpan={6} className="py-8 text-center text-muted-foreground">
                  {t('empty')}
                </TableCell>
              </TableRow>
            )}
            {tokens.map((token) => (
              <TableRow key={token.id}>
                <TableCell className="pl-4">
                  <div className="grid">
                    <span>{token.name}</span>
                    <span className="font-mono text-xs text-muted-foreground">{token.prefix}…</span>
                  </div>
                </TableCell>
                <TableCell>
                  <Scopes scopes={token.scopes} />
                </TableCell>
                <TableCell className="font-mono">{token.created_by}</TableCell>
                <TableCell className="text-muted-foreground">
                  {token.last_used_at ? (
                    <div className="grid">
                      <span>{formatAgo(token.last_used_at, now)}</span>
                      <span className="font-mono text-xs">{token.last_used_ip}</span>
                    </div>
                  ) : (
                    t('never')
                  )}
                </TableCell>
                <TableCell>
                  <Expiry at={token.expires_at} now={now} />
                </TableCell>
                <TableCell className="pr-4 text-right">
                  <Confirm
                    trigger={
                      <Button variant="outline" size="sm" className="text-destructive">
                        {t('revoke')}
                      </Button>
                    }
                    title={t('revokeTitle', { name: token.name })}
                    description={t('revokeText')}
                    action={t('revoke')}
                    onConfirm={() =>
                      revoke.mutate(token.id, {
                        onSuccess: () => toast.success(t('revoked', { name: token.name })),
                        onError: (e) => toast.error(e.message),
                      })
                    }
                  />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <NewTokenDialog open={adding} onOpenChange={setAdding} />
    </div>
  );
}
