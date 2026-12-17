import { useState } from 'react';
import { toast } from 'sonner';

import type { Workspace } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { PageTitle } from '@/shared/components/page-title';
import { UsageBar } from '@/shared/components/usage-bar';
import { formatDate } from '@/shared/lib/format';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { useDeleteWorkspace, useWorkspaces } from './api';
import { WorkspaceDialog } from './components/workspace-dialog';

const DEFAULT = 'default';
const counted = (n: number) => n.toLocaleString('en-US');

/**
 * Workspaces split the panel between tenants: each has its own users,
 * groups and admins, under limits set here. Nodes stay shared.
 */
export function WorkspacesPage() {
  const workspaces = useWorkspaces().data ?? [];
  const remove = useDeleteWorkspace();
  const [editing, setEditing] = useState<{ workspace?: Workspace } | null>(null);

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title="Workspaces"
        count={String(workspaces.length)}
        summary="Each workspace has its own users, groups and admins. Nodes are shared."
        actions={<Button onClick={() => setEditing({})}>New workspace</Button>}
      />
      {workspaces.length === 1 && (
        <p className="text-sm text-muted-foreground">
          Everything is in Default. Create a second workspace to hand a reseller or team their own
          users under their own limits; workspace controls appear across the console then.
        </p>
      )}
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            <TableRow>
              <TableHead className="pl-4">Workspace</TableHead>
              <TableHead className="w-44">Users</TableHead>
              <TableHead className="w-44">Traffic this month</TableHead>
              <TableHead className="w-36">Groups</TableHead>
              <TableHead className="text-right">Devices per user</TableHead>
              <TableHead className="pr-4" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {workspaces.map((w) => (
              <TableRow key={w.id}>
                <TableCell className="pl-4">
                  <div className="grid">
                    <span>
                      {w.name}
                      {w.id === DEFAULT && (
                        <Badge variant="outline" className="ml-2">
                          Built in
                        </Badge>
                      )}
                    </span>
                    <span className="text-xs text-muted-foreground">
                      Created {formatDate(w.created_at)}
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
                  {w.quota.max_device_limit ?? 'No cap'}
                </TableCell>
                <TableCell className="pr-4 text-right">
                  <div className="flex justify-end gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => setEditing({ workspace: w })}
                    >
                      Edit
                    </Button>
                    <Confirm
                      trigger={
                        <Button
                          variant="outline"
                          size="sm"
                          className="text-destructive"
                          disabled={w.id === DEFAULT || w.usage.users + w.usage.groups > 0}
                        >
                          Delete
                        </Button>
                      }
                      title={`Delete ${w.name}?`}
                      description="Only a workspace with no users, groups or admins can be deleted."
                      action="Delete"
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
      <p className="text-xs text-muted-foreground">
        Traffic counts the current UTC month. Past the traffic limit the workspace cannot add users;
        its existing users keep working, each within their own limit.
      </p>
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
