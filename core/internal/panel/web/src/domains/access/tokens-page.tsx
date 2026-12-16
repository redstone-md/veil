import { useState } from 'react';
import { toast } from 'sonner';

import type { ApiToken } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { PageTitle } from '@/shared/components/page-title';
import { useClock } from '@/shared/lib/clock';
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
  if (!at) return <span className="text-muted-foreground">Never</span>;
  const note = expiryNote(at, now);
  return (
    <span
      className={cn(
        note?.tone === 'bad' && 'text-destructive',
        note?.tone === 'warn' && 'text-chart-3',
      )}
    >
      {note && at <= now ? 'Expired' : formatDate(at)}
    </span>
  );
}

/** Tokens programs use to call the API, each acting for the admin who made it. */
export function TokensPage() {
  const tokens = useTokens().data ?? [];
  const revoke = useRevokeToken();
  const now = useClock((t) => Math.floor(t / 60) * 60);
  const [adding, setAdding] = useState(false);

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title="API tokens"
        count={String(tokens.length)}
        summary="Programs send a token as “Authorization: Bearer …”. It acts for the admin who made it, within that admin's role."
        actions={<Button onClick={() => setAdding(true)}>New token</Button>}
      />
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            <TableRow>
              <TableHead className="pl-4">Token</TableHead>
              <TableHead>Scopes</TableHead>
              <TableHead>Created by</TableHead>
              <TableHead>Last used</TableHead>
              <TableHead>Expires</TableHead>
              <TableHead className="pr-4" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {tokens.length === 0 && (
              <TableRow>
                <TableCell colSpan={6} className="py-8 text-center text-muted-foreground">
                  No tokens yet. Create one for each program, so each can be revoked alone.
                </TableCell>
              </TableRow>
            )}
            {tokens.map((t) => (
              <TableRow key={t.id}>
                <TableCell className="pl-4">
                  <div className="grid">
                    <span>{t.name}</span>
                    <span className="font-mono text-xs text-muted-foreground">{t.prefix}…</span>
                  </div>
                </TableCell>
                <TableCell>
                  <Scopes scopes={t.scopes} />
                </TableCell>
                <TableCell className="font-mono">{t.created_by}</TableCell>
                <TableCell className="text-muted-foreground">
                  {t.last_used_at ? (
                    <div className="grid">
                      <span>{formatAgo(t.last_used_at, now)}</span>
                      <span className="font-mono text-xs">{t.last_used_ip}</span>
                    </div>
                  ) : (
                    'Never'
                  )}
                </TableCell>
                <TableCell>
                  <Expiry at={t.expires_at} now={now} />
                </TableCell>
                <TableCell className="pr-4 text-right">
                  <Confirm
                    trigger={
                      <Button variant="outline" size="sm" className="text-destructive">
                        Revoke
                      </Button>
                    }
                    title={`Revoke ${t.name}?`}
                    description="Programs using this token get 401 from the next request."
                    action="Revoke"
                    onConfirm={() =>
                      revoke.mutate(t.id, {
                        onSuccess: () => toast.success(`${t.name} revoked`),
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
