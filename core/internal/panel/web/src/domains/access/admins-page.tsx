import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useWorkspaceChrome } from '@/domains/workspaces/api';
import { useCan, useMe } from '@/shared/api/me';
import type { Admin } from '@/shared/api/types';
import { PageTitle } from '@/shared/components/page-title';
import { useClock } from '@/shared/lib/clock';
import { formatAgo, formatDate } from '@/shared/lib/format';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { useAdmins } from './api';
import { AdminActions } from './components/admin-actions';
import { NewAdminDialog } from './components/new-admin-dialog';
import { accessLabel } from './labels';

/** Which second factors an admin has; the panel never shows more than that. */
function TwoStepBadge({ admin }: { admin: Admin }) {
  const { t } = useTranslation('access', { keyPrefix: 'admins' });
  const parts = [
    admin.totp && t('app'),
    admin.passkeys > 0 && t('passkeys', { count: admin.passkeys }),
  ].filter(Boolean);
  if (parts.length === 0) return <span className="text-muted-foreground">{t('off')}</span>;
  return <Badge variant="secondary">{parts.join(' · ')}</Badge>;
}

/** Who can sign in to the panel, with which role. */
export function AdminsPage() {
  const admins = useAdmins().data ?? [];
  const me = useMe().data;
  const can = useCan();
  const now = useClock((t) => Math.floor(t / 60) * 60);
  const [adding, setAdding] = useState(false);
  const { nameOf } = useWorkspaceChrome();
  const { t } = useTranslation('access', { keyPrefix: 'admins' });

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title={t('title')}
        count={String(admins.length)}
        summary={t('summary')}
        actions={<Button onClick={() => setAdding(true)}>{t('add')}</Button>}
      />
      {admins.length === 1 && <p className="text-sm text-muted-foreground">{t('onlyAdmin')}</p>}
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            <TableRow>
              <TableHead className="pl-4">{t('col.admin')}</TableHead>
              <TableHead>{t('col.access')}</TableHead>
              <TableHead>{t('col.status')}</TableHead>
              <TableHead>{t('col.twoStep')}</TableHead>
              <TableHead>{t('col.lastSignIn')}</TableHead>
              <TableHead>{t('col.added')}</TableHead>
              <TableHead className="pr-4" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {admins.map((a) => {
              const self = a.username === me?.username;
              const manageable = !self && (a.role !== 'owner' || can('owners:manage'));
              return (
                <TableRow key={a.username}>
                  <TableCell className="pl-4 font-mono">
                    {a.username}
                    {self && (
                      <Badge variant="secondary" className="ml-2 font-sans">
                        {t('you')}
                      </Badge>
                    )}
                  </TableCell>
                  <TableCell>
                    <Badge variant={a.role === 'owner' ? 'default' : 'outline'}>
                      {accessLabel(a.role, a.workspaces, nameOf)}
                    </Badge>
                  </TableCell>
                  <TableCell className={a.disabled ? 'text-muted-foreground' : undefined}>
                    {a.disabled ? t('disabled') : t('active')}
                  </TableCell>
                  <TableCell>
                    <TwoStepBadge admin={a} />
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    {a.last_login ? formatAgo(a.last_login, now) : t('never')}
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    {formatDate(a.created_at)}
                  </TableCell>
                  <TableCell className="pr-4 text-right">
                    {manageable && <AdminActions admin={a} />}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </div>
      <p className="text-xs text-muted-foreground">{t('footnote')}</p>
      <NewAdminDialog open={adding} onOpenChange={setAdding} />
    </div>
  );
}
