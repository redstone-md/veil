import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { Link } from 'react-router';
import { toast } from 'sonner';

import { useCan } from '@/domains/access/api';
import { useWorkspaceChrome } from '@/domains/workspaces/api';
import type { Group } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { PageTitle } from '@/shared/components/page-title';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { useDefaults, useDeleteGroup, useGroups } from './api';
import { GroupNameDialog } from './components/group-name-dialog';

/** Groups tie users to nodes: a user's link carries every node of their groups. */
export function GroupsPage() {
  const groups = useGroups().data ?? [];
  const defaultGroup = useDefaults().data?.group_id;
  const remove = useDeleteGroup();
  const [editing, setEditing] = useState<{ group?: Group } | null>(null);
  const write = useCan()('groups:write');
  const { mixed, nameOf } = useWorkspaceChrome();
  const { t } = useTranslation(['groups', 'common']);

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title={t('title')}
        count={String(groups.length)}
        summary={t('summary')}
        actions={write && <Button onClick={() => setEditing({})}>{t('new')}</Button>}
      />
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            <TableRow>
              <TableHead className="pl-4">{t('col.group')}</TableHead>
              {mixed && <TableHead>{t('col.workspace')}</TableHead>}
              <TableHead className="text-right">{t('col.nodes')}</TableHead>
              <TableHead className="text-right">{t('col.users')}</TableHead>
              <TableHead className="pr-4" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {groups.map((g) => (
              <TableRow key={g.id}>
                <TableCell className="pl-4">
                  <span className="mr-2">{g.name}</span>
                  {g.id === defaultGroup && <Badge variant="outline">{t('newUsersJoin')}</Badge>}
                </TableCell>
                {mixed && <TableCell>{nameOf(g.workspace)}</TableCell>}
                <TableCell className="text-right tabular-nums">{g.nodes}</TableCell>
                <TableCell className="text-right tabular-nums">
                  <Link to={`/users?group=${encodeURIComponent(g.id)}`} className="hover:underline">
                    {g.users}
                  </Link>
                </TableCell>
                <TableCell className="pr-4 text-right">
                  {write && (
                    <div className="flex justify-end gap-2">
                      <Button variant="outline" size="sm" onClick={() => setEditing({ group: g })}>
                        {t('rename')}
                      </Button>
                      <Confirm
                        trigger={
                          <Button
                            variant="outline"
                            size="sm"
                            className="text-destructive"
                            disabled={g.id === defaultGroup || g.nodes + g.users > 0}
                          >
                            {t('common:delete')}
                          </Button>
                        }
                        title={t('deleteTitle', { name: g.name })}
                        description={t('deleteText')}
                        action={t('common:delete')}
                        onConfirm={() =>
                          remove.mutate(g.id, { onError: (e) => toast.error(e.message) })
                        }
                      />
                    </div>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <p className="text-xs text-muted-foreground">{t('footnote')}</p>
      {editing && (
        <GroupNameDialog group={editing.group} open onOpenChange={(o) => !o && setEditing(null)} />
      )}
    </div>
  );
}
