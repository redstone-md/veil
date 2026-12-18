import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import type { Workspace } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { PageTitle } from '@/shared/components/page-title';
import { UsageBar } from '@/shared/components/usage-bar';
import { formatDate, formatNumber } from '@/shared/lib/format';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { DEFAULT_WORKSPACE, useDeleteWorkspace, useWorkspaces, workspaceName } from './api';
import { WorkspaceDialog } from './components/workspace-dialog';

const counted = (n: number) => formatNumber(n);

/**
 * Workspaces split the panel between tenants: each has its own users,
 * groups and admins, under limits set here. Nodes stay shared.
 */
export function WorkspacesPage() {
  const workspaces = useWorkspaces().data ?? [];
  const remove = useDeleteWorkspace();
  const [editing, setEditing] = useState<{ workspace?: Workspace } | null>(null);
  const { t } = useTranslation(['workspaces', 'common']);

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title={t('title')}
        count={String(workspaces.length)}
        summary={t('summary')}
        actions={<Button onClick={() => setEditing({})}>{t('new')}</Button>}
      />
      {workspaces.length === 1 && (
        <p className="text-sm text-muted-foreground">{t('onlyDefault')}</p>
      )}
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            <TableRow>
              <TableHead className="pl-4">{t('col.workspace')}</TableHead>
              <TableHead className="w-44">{t('col.users')}</TableHead>
              <TableHead className="w-44">{t('col.traffic')}</TableHead>
              <TableHead className="w-36">{t('col.groups')}</TableHead>
              <TableHead className="text-right">{t('col.devices')}</TableHead>
              <TableHead className="pr-4" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {workspaces.map((w) => (
              <TableRow key={w.id}>
                <TableCell className="pl-4">
                  <div className="grid">
                    <span>
                      {workspaceName(w)}
                      {w.id === DEFAULT_WORKSPACE && (
                        <Badge variant="outline" className="ml-2">
                          {t('builtIn')}
                        </Badge>
                      )}
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {t('created', { date: formatDate(w.created_at) })}
                    </span>
                  </div>
                </TableCell>
                <TableCell>
                  <UsageBar used={w.usage.users} limit={w.quota.max_users} format={counted} />
                </TableCell>
                <TableCell>
                  <UsageBar used={w.usage.traffic_bytes} limit={w.quota.max_traffic_bytes} />
                </TableCell>
                <TableCell>
                  <UsageBar used={w.usage.groups} limit={w.quota.max_groups} format={counted} />
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {w.quota.max_device_limit ?? t('noCap')}
                </TableCell>
                <TableCell className="pr-4 text-right">
                  <div className="flex justify-end gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => setEditing({ workspace: w })}
                    >
                      {t('common:edit')}
                    </Button>
                    <Confirm
                      trigger={
                        <Button
                          variant="outline"
                          size="sm"
                          className="text-destructive"
                          disabled={
                            w.id === DEFAULT_WORKSPACE || w.usage.users + w.usage.groups > 0
                          }
                        >
                          {t('common:delete')}
                        </Button>
                      }
                      title={t('deleteTitle', { name: workspaceName(w) })}
                      description={t('deleteText')}
                      action={t('common:delete')}
                      onConfirm={() =>
                        remove.mutate(w.id, { onError: (e) => toast.error(e.message) })
                      }
                    />
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <p className="text-xs text-muted-foreground">{t('footnote')}</p>
      {editing && (
        <WorkspaceDialog
          workspace={editing.workspace}
          open
          onOpenChange={(o) => !o && setEditing(null)}
        />
      )}
    </div>
  );
}
