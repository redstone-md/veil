import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { Link } from 'react-router';
import { toast } from 'sonner';

import { useCan } from '@/domains/access/api';
import { i18n } from '@/shared/i18n';
import { formatNumber } from '@/shared/lib/format';
import { Confirm } from '@/shared/components/confirm';
import { PageTitle } from '@/shared/components/page-title';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table';

import { isJoined, useNodes } from '../api';
import { useDeleteProfile, useProfiles } from '../control/api';
import { profileStateLabel } from '../control/labels';
import type { NodeProfile } from '../control/types';
import { ProfileDialog } from './components/profile-dialog';

/** One line on what a profile sets. */
function summary(p: NodeProfile): string {
  const parts = (p.settings.transports ?? []).map(
    (t) => `${t.type} ${t.listen}${t.target_sni ? ` → ${t.target_sni}` : ''}${t.path ?? ''}`,
  );
  if (p.settings.deny_domains || p.settings.deny_cidrs)
    parts.push(i18n.t('nodes:profiles.denyLists'));
  return parts.join(', ') || i18n.t('nodes:profiles.nothing');
}

/** Node profiles: settings pushed from the panel to the nodes they are assigned to. */
export function ProfilesPage() {
  const { t } = useTranslation(['nodes', 'common']);
  const profiles = useProfiles().data ?? [];
  const nodes = (useNodes().data ?? []).filter(isJoined);
  const remove = useDeleteProfile();
  const manage = useCan()('nodes:manage');
  const [editing, setEditing] = useState<{ profile?: NodeProfile } | null>(null);
  const nodeName = new Map(nodes.map((n) => [n.id, n]));

  return (
    <div className="grid gap-4 p-4 md:p-6">
      <PageTitle
        title={t('profiles.title')}
        count={formatNumber(profiles.length)}
        summary={t('profiles.summary')}
        actions={manage && <Button onClick={() => setEditing({})}>{t('profiles.new')}</Button>}
      />
      <div className="overflow-hidden rounded-md border">
        <Table>
          <TableHeader className="bg-muted">
            <TableRow>
              <TableHead className="pl-4">{t('profiles.profile')}</TableHead>
              <TableHead>{t('profiles.settings')}</TableHead>
              <TableHead className="text-right">{t('profiles.revision')}</TableHead>
              <TableHead>{t('list.label')}</TableHead>
              <TableHead className="pr-4" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {profiles.map((p) => (
              <TableRow key={p.id}>
                <TableCell className="pl-4 font-medium">{p.name}</TableCell>
                <TableCell className="max-w-80 truncate font-mono text-xs text-muted-foreground">
                  {summary(p)}
                </TableCell>
                <TableCell className="text-right tabular-nums">{p.revision}</TableCell>
                <TableCell>
                  <div className="flex flex-wrap gap-1">
                    {p.node_ids.map((id) => {
                      const n = nodeName.get(id);
                      return (
                        <Link key={id} to={`/nodes?node=${encodeURIComponent(id)}`}>
                          <Badge variant="outline">
                            {n?.name ?? id}
                            {n && ` · ${profileStateLabel(n.profile.state)}`}
                          </Badge>
                        </Link>
                      );
                    })}
                    {p.node_ids.length === 0 && (
                      <span className="text-muted-foreground">{t('profiles.none')}</span>
                    )}
                  </div>
                </TableCell>
                <TableCell className="pr-4 text-right">
                  {manage && (
                    <div className="flex justify-end gap-2">
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => setEditing({ profile: p })}
                      >
                        {t('common:edit')}
                      </Button>
                      <Confirm
                        trigger={
                          <Button
                            variant="outline"
                            size="sm"
                            className="text-destructive"
                            disabled={p.node_ids.length > 0}
                          >
                            {t('common:delete')}
                          </Button>
                        }
                        title={t('profiles.deleteTitle', { name: p.name })}
                        description={t('profiles.deleteDescription')}
                        action={t('common:delete')}
                        onConfirm={() =>
                          remove.mutate(p.id, { onError: (e) => toast.error(e.message) })
                        }
                      />
                    </div>
                  )}
                </TableCell>
              </TableRow>
            ))}
            {profiles.length === 0 && (
              <TableRow>
                <TableCell colSpan={5} className="h-24 text-center text-muted-foreground">
                  {t('profiles.empty')}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
      {editing && (
        <ProfileDialog
          profile={editing.profile}
          open
          onOpenChange={(open) => !open && setEditing(null)}
        />
      )}
    </div>
  );
}
