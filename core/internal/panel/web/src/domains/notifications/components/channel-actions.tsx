import { useTranslation } from 'react-i18next';
import { MoreHorizontal } from 'lucide-react';
import { useState } from 'react';
import { toast } from 'sonner';

import { i18n } from '@/shared/i18n';

import { SecretOnce } from '@/domains/access/components/secret-once';
import { Confirm } from '@/shared/components/confirm';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';

import { useDeleteChannel, usePatchChannel, useRotateSecret, useTestChannel } from '../api';
import type { Attempt, Channel } from '../types';
import { attemptResult } from './delivery-status';

const failed = (e: Error) => toast.error(e.message);

/** A test's outcome in one line per destination. */
function testSummary(name: string, attempts: Attempt[]) {
  const bad = attempts.filter((a) => !a.ok);
  if (bad.length === 0) {
    toast.success(i18n.t('notifications:actions.testOk', { name }));
    return;
  }
  toast.error(i18n.t('notifications:actions.testFailed', { name }), {
    description: bad
      .map((a) => [a.target, attemptResult(a), a.error].filter(Boolean).join(': '))
      .join('\n'),
  });
}

type Props = { channel: Channel; onEdit: () => void; onLog: () => void };

/** A channel's row menu: test, delivery log, edit, pause, new secret, removal. */
export function ChannelActions({ channel, onEdit, onLog }: Props) {
  const test = useTestChannel();
  const patch = usePatchChannel();
  const rotate = useRotateSecret();
  const remove = useDeleteChannel();
  const [confirm, setConfirm] = useState<'rotate' | 'delete' | null>(null);
  const [secret, setSecret] = useState<string | null>(null);
  const { id, name } = channel;
  const { t } = useTranslation(['notifications', 'common']);

  return (
    <div className="flex items-center justify-end gap-1">
      <Button
        variant="outline"
        size="sm"
        disabled={test.isPending}
        onClick={() =>
          test.mutate(id, { onSuccess: (res) => testSummary(name, res.attempts), onError: failed })
        }
      >
        {t('actions.test')}
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon" aria-label={t('actions.menu', { name })}>
            <MoreHorizontal className="size-4" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onSelect={onLog}>{t('actions.log')}</DropdownMenuItem>
          <DropdownMenuItem onSelect={onEdit}>{t('common:edit')}</DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => patch.mutate({ id, enabled: !channel.enabled }, { onError: failed })}
          >
            {channel.enabled ? t('actions.pause') : t('actions.resume')}
          </DropdownMenuItem>
          {channel.kind === 'webhook' && (
            <DropdownMenuItem onSelect={() => setConfirm('rotate')}>
              {t('actions.newSecret')}
            </DropdownMenuItem>
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={() => setConfirm('delete')}>
            {t('common:remove')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Confirm
        open={confirm === 'rotate'}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={t('actions.rotateTitle', { name })}
        description={t('actions.rotateText')}
        action={t('actions.rotate')}
        onConfirm={() =>
          rotate.mutate(id, { onSuccess: (res) => setSecret(res.secret ?? null), onError: failed })
        }
      />
      <Confirm
        open={confirm === 'delete'}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={t('actions.removeTitle', { name })}
        description={t('actions.removeText')}
        action={t('common:remove')}
        onConfirm={() =>
          remove.mutate(id, {
            onSuccess: () => toast.success(t('actions.removed', { name })),
            onError: failed,
          })
        }
      />
      <Dialog open={secret !== null} onOpenChange={(o) => !o && setSecret(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('actions.secretTitle', { name })}</DialogTitle>
          </DialogHeader>
          {secret && <SecretOnce title={t('actions.secret')} secret={secret} />}
          <DialogFooter>
            <Button onClick={() => setSecret(null)}>{t('common:done')}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
