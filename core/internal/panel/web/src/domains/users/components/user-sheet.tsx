import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { toast } from 'sonner';

import { useCan } from '@/domains/access/api';
import { RecentActivity } from '@/domains/audit/components/recent-activity';
import { UserUsageHistory } from '@/domains/usage/components/usage-history-card';
import type { Group, User } from '@/shared/api/types';
import { Confirm } from '@/shared/components/confirm';
import { UsageBar } from '@/shared/components/usage-bar';
import { UserStatusLabel } from '@/shared/components/user-status';
import { formatBytes, formatDate, formatNumber } from '@/shared/lib/format';
import { Button } from '@/shared/ui/button';
import { Separator } from '@/shared/ui/separator';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/shared/ui/sheet';

import { resetStrategyLabel } from '../labels';
import { useDeleteUsers, usePatchUser, useResetKey, useResetUsage } from '../api';
import { EditUserDialog } from './edit-user-dialog';
import { TagBadges } from './tag-badges';
import { UserDevices } from './user-devices';
import { UserLink } from './user-link';

type Props = {
  user?: User;
  groups: Group[];
  nodeNames: Map<string, string>;
  fleet: boolean;
  onClose: () => void;
};

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="grid gap-3">
      <h3 className="text-sm font-medium">{title}</h3>
      {children}
    </section>
  );
}

/** One user: their link, use, limits and devices, with the actions on them. */
export function UserSheet({ user, groups, nodeNames, fleet, onClose }: Props) {
  const { t } = useTranslation(['users', 'common']);
  const [editing, setEditing] = useState(false);
  const patch = usePatchUser();
  const reset = useResetKey();
  const resetUsage = useResetUsage();
  const remove = useDeleteUsers();
  const can = useCan();
  const groupName = new Map(groups.map((g) => [g.id, g.name]));

  return (
    <Sheet open={user !== undefined} onOpenChange={(next) => !next && onClose()}>
      <SheetContent
        className="w-full gap-0 sm:max-w-md"
        onOpenAutoFocus={(e) => e.preventDefault()}
      >
        {user && (
          <>
            <SheetHeader className="border-b">
              <SheetTitle className="font-mono">{user.name}</SheetTitle>
              <SheetDescription className="flex items-center gap-2">
                <UserStatusLabel status={user.status} />
                <span>· {t('sheet.created', { date: formatDate(user.created_at) })}</span>
              </SheetDescription>
            </SheetHeader>
            <div className="grid flex-1 content-start gap-6 overflow-y-auto p-4">
              {can('users:links') && (
                <>
                  <UserLink id={user.id} />
                  <Separator />
                </>
              )}
              <Section title={t('col.traffic')}>
                <UsageBar used={user.used_bytes} limit={user.quota_bytes} />
                <p className="text-xs text-muted-foreground">
                  {user.next_reset_at
                    ? t('sheet.resetsOn', { date: formatDate(user.next_reset_at) })
                    : t('sheet.neverResets')}
                </p>
                {fleet && user.usage_by_node.length > 0 && (
                  <ul className="grid gap-1 text-xs">
                    {user.usage_by_node.map((u) => (
                      <li key={u.node_id} className="flex justify-between">
                        <span className="font-mono text-muted-foreground">
                          {nodeNames.get(u.node_id) ?? u.node_id}
                        </span>
                        <span className="tabular-nums">{formatBytes(u.bytes)}</span>
                      </li>
                    ))}
                  </ul>
                )}
              </Section>
              <Section title={t('sheet.limits')}>
                <dl className="grid gap-2 text-sm">
                  {[
                    [
                      t('col.traffic'),
                      user.quota_bytes ? formatBytes(user.quota_bytes) : t('common:noLimit'),
                    ],
                    [t('sheet.resets'), resetStrategyLabel(user.reset_strategy)],
                    [
                      t('col.expires'),
                      user.on_hold_days !== undefined
                        ? t('sheet.holdDays', { count: user.on_hold_days })
                        : user.expires_at
                          ? formatDate(user.expires_at)
                          : t('col.never'),
                    ],
                    [
                      t('col.devices'),
                      user.device_limit === null
                        ? t('form.panelDefault')
                        : user.device_limit === 0
                          ? t('form.unlimited')
                          : formatNumber(user.device_limit),
                    ],
                    ...(fleet
                      ? [
                          [
                            t('form.groups'),
                            user.groups.map((g) => groupName.get(g) ?? g).join(', '),
                          ],
                        ]
                      : []),
                  ].map(([k, v]) => (
                    <div key={k} className="flex justify-between gap-4">
                      <dt className="text-muted-foreground">{k}</dt>
                      <dd className="text-right">{v}</dd>
                    </div>
                  ))}
                </dl>
              </Section>
              {(user.tags.length > 0 || user.note) && (
                <Section title={t('sheet.notes')}>
                  {user.tags.length > 0 && <TagBadges tags={user.tags} />}
                  {user.note && (
                    <p className="text-sm whitespace-pre-wrap text-muted-foreground">{user.note}</p>
                  )}
                </Section>
              )}
              <Section title={t('sheet.history')}>
                <UserUsageHistory userId={user.id} />
              </Section>
              <Section title={t('col.devices')}>
                <UserDevices
                  userId={user.id}
                  nodeNames={nodeNames}
                  canRemove={can('users:write')}
                />
              </Section>
              {can('audit:read') && (
                <Section title={t('sheet.activity')}>
                  <RecentActivity target={user.id} />
                </Section>
              )}
            </div>
            <SheetFooter className="flex-row flex-wrap border-t">
              {can('users:write') && (
                <>
                  <Button variant="outline" onClick={() => setEditing(true)}>
                    {t('common:edit')}
                  </Button>
                  <Confirm
                    trigger={<Button variant="outline">{t('sheet.resetKey')}</Button>}
                    title={t('sheet.resetKeyTitle')}
                    description={t('sheet.resetKeyDescription')}
                    action={t('sheet.resetKey')}
                    onConfirm={() =>
                      reset.mutate(user.id, { onSuccess: () => toast.success(t('sheet.newKey')) })
                    }
                  />
                </>
              )}
              {can('users:billing') && (
                <Confirm
                  trigger={<Button variant="outline">{t('bulk.reset')}</Button>}
                  title={t('sheet.resetTrafficTitle')}
                  description={t('bulk.resetDescription')}
                  action={t('bulk.reset')}
                  onConfirm={() =>
                    resetUsage.mutate([user.id], {
                      onSuccess: () => toast.success(t('bulk.resetDone')),
                    })
                  }
                />
              )}
              {can('users:write') && (
                <Button
                  variant="outline"
                  disabled={patch.isPending}
                  onClick={() =>
                    patch.mutate({
                      id: user.id,
                      status: user.status === 'revoked' ? 'active' : 'revoked',
                    })
                  }
                >
                  {user.status === 'revoked' ? t('bulk.enable') : t('bulk.disable')}
                </Button>
              )}
              {can('users:delete') && (
                <Confirm
                  trigger={
                    <Button variant="outline" className="ml-auto text-destructive">
                      {t('common:delete')}
                    </Button>
                  }
                  title={t('sheet.deleteTitle', { name: user.name })}
                  description={t('sheet.deleteDescription')}
                  action={t('common:delete')}
                  onConfirm={() => remove.mutate([user.id], { onSuccess: onClose })}
                />
              )}
            </SheetFooter>
            <EditUserDialog
              user={user}
              groups={groups}
              fleet={fleet}
              open={editing}
              onOpenChange={setEditing}
            />
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}
