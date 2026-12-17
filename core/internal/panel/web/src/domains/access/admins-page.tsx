import { useState } from 'react';

import { useWorkspaceChrome } from '@/domains/workspaces/api';
import type { Admin } from '@/shared/api/types';
import { PageTitle } from '@/shared/components/page-title';
import { useClock } from '@/shared/lib/clock';
import { formatAgo, formatDate } from '@/shared/lib/format';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { useAdmins, useCan, useMe } from './api';
import { AdminActions } from './components/admin-actions';
import { NewAdminDialog } from './components/new-admin-dialog';
import { accessLabel } from './labels';

/** Which second factors an admin has; the panel never shows more than that. */
function TwoStepBadge({ admin }: { admin: Admin }) {
  const parts = [
    admin.totp && 'App',
    admin.passkeys > 0 && (admin.passkeys === 1 ? '1 passkey' : `${admin.passkeys} passkeys`),
  ].filter(Boolean);
  if (parts.length === 0) return <span className="text-muted-foreground">Off</span>;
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

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title="Admins"
        count={String(admins.length)}
        summary="Who can sign in to this panel and what their role lets them change."
        actions={<Button onClick={() => setAdding(true)}>Add admin</Button>}
      />
      {admins.length === 1 && (
        <p className="text-sm text-muted-foreground">
          You are the only admin. Add someone with a role that fits their work: operators run users
          and nodes, viewers only look, billing handles limits and expiry.
        </p>
      )}
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            <TableRow>
              <TableHead className="pl-4">Admin</TableHead>
              <TableHead>Access</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Two-step</TableHead>
              <TableHead>Last sign-in</TableHead>
              <TableHead>Added</TableHead>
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
                        You
                      </Badge>
                    )}
                  </TableCell>
                  <TableCell>
                    <Badge variant={a.role === 'owner' ? 'default' : 'outline'}>
                      {accessLabel(a.role, a.workspaces, nameOf)}
                    </Badge>
                  </TableCell>
                  <TableCell className={a.disabled ? 'text-muted-foreground' : undefined}>
                    {a.disabled ? 'Disabled' : 'Active'}
                  </TableCell>
                  <TableCell>
                    <TwoStepBadge admin={a} />
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    {a.last_login ? formatAgo(a.last_login, now) : 'Never'}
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
      <p className="text-xs text-muted-foreground">
        Changing a role, disabling sign-in or resetting a password signs that admin out. The last
        owner cannot be demoted or removed.
      </p>
      <NewAdminDialog open={adding} onOpenChange={setAdding} />
    </div>
  );
}
